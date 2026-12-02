import { Alert, Anchor, Badge, Button, Group, List, Loader, Progress, Spoiler, Stack, Text, ThemeIcon, Title, VisuallyHidden } from '@mantine/core';
import { IconCheck, IconDownload, IconExternalLink, IconMail, IconShieldCheck, IconX } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { callWorker, type ExportDocument, type ExportFormat, type MatchPreviewView, type TailoringView } from '../shared/messages';
import { statusText, useErrorText } from '../shared/ui/app';

/** Theme colour names for a score (0–100). */
export function scoreColour(score: number): string {
  if (score >= 70) return 'teal';
  if (score >= 40) return 'yellow';
  return 'red';
}

function ScoreBar({ score, label, 'data-testid': testId }: { score: number; label: string; 'data-testid': string }) {
  const { i18n } = useTranslation();
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 0 }).format(score / 100);
  return (
    <Stack gap={4}>
      <Group justify="space-between">
        <Text size="sm" fw={600}>
          {label}
        </Text>
        <Text fw={700} data-testid={testId}>
          {percent}
        </Text>
      </Group>
      <Progress.Root size="lg">
        <Progress.Section value={score} color={scoreColour(score)} aria-label={label} />
      </Progress.Root>
    </Stack>
  );
}

function Keywords({ label, words, color, 'data-testid': testId }: { label: string; words: string[]; color: string; 'data-testid': string }) {
  if (words.length === 0) return null;
  return (
    <Stack gap={4} data-testid={testId} role="group" aria-label={label}>
      <Text size="sm" fw={600}>
        {label}
      </Text>
      <Group gap={4}>
        {words.map((word) => (
          <Badge key={word} variant="light" color={color} tt="none">
            {word}
          </Badge>
        ))}
      </Group>
    </Stack>
  );
}

/** The keyword match without AI, while AI is not set up. */
export function MatchPreviewCard({ preview }: { preview: MatchPreviewView }) {
  const { t } = useTranslation();
  return (
    <Stack gap="xs" data-testid="match-preview">
      <Title order={3} size="h6">
        {t('panel.match.previewTitle')}
      </Title>
      {preview.keywords.length === 0 ? (
        <Text size="sm">{t('panel.match.noKeywords')}</Text>
      ) : (
        <>
          <ScoreBar score={preview.score} label={t('panel.match.score')} data-testid="match-preview-score" />
          <Keywords label={t('panel.match.matched')} words={preview.matchedKeywords} color="brand" data-testid="match-preview-matched" />
          <Keywords label={t('panel.match.missing')} words={preview.missingKeywords} color="red" data-testid="match-preview-missing" />
        </>
      )}
    </Stack>
  );
}

type DownloadKey = `${ExportDocument}:${ExportFormat}`;

/** Downloads through the worker (it holds the token); the last outcome stays on screen. */
function useDownloads(tailoringId: string) {
  const [busy, setBusy] = useState<DownloadKey | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  const download = (document: ExportDocument, format: ExportFormat): void => {
    setBusy(`${document}:${format}`);
    setDone(null);
    setError(null);
    callWorker('tailoring/download', { tailoringId, document, format })
      .then(({ filename }) => {
        setDone(filename);
      })
      .catch((failure: unknown) => {
        setError(failure);
      })
      .finally(() => {
        setBusy(null);
      });
  };
  return { busy, done, error, download };
}

function CoverLetterRow({
  tailoring,
  writing,
  onWrite,
  downloads,
}: {
  tailoring: TailoringView;
  writing: boolean;
  onWrite: () => void;
  downloads: ReturnType<typeof useDownloads>;
}) {
  const { t } = useTranslation();
  const letter = tailoring.coverLetter;
  const inFlight = writing || letter?.status === 'pending' || letter?.status === 'running';
  return (
    <Stack gap={6} data-testid="cover-letter">
      <Title order={3} size="h6">
        {t('panel.result.letter.heading')}
      </Title>
      {inFlight ? (
        <Group gap="xs" role="status">
          <Loader size="xs" aria-hidden="true" />
          <Text size="sm">{t('panel.result.letter.writing')}</Text>
        </Group>
      ) : null}
      {!inFlight && letter?.status === 'failed' ? (
        <Text size="sm" role="alert">
          {t('panel.result.letter.failed', { reason: statusText(t, letter.errorCode ?? undefined) })}
        </Text>
      ) : null}
      {letter?.available === true ? (
        <Group gap="xs" grow>
          <Button
            variant="default"
            size="compact-sm"
            leftSection={<IconDownload aria-hidden="true" size={14} />}
            loading={downloads.busy === 'cover_letter:pdf'}
            disabled={downloads.busy !== null}
            onClick={() => {
              downloads.download('cover_letter', 'pdf');
            }}
          >
            {t('panel.result.letter.pdf')}
          </Button>
          <Button
            variant="default"
            size="compact-sm"
            leftSection={<IconDownload aria-hidden="true" size={14} />}
            loading={downloads.busy === 'cover_letter:docx'}
            disabled={downloads.busy !== null}
            onClick={() => {
              downloads.download('cover_letter', 'docx');
            }}
          >
            {t('panel.result.letter.docx')}
          </Button>
        </Group>
      ) : null}
      {!inFlight && letter?.available !== true ? (
        <Button variant="default" size="compact-sm" leftSection={<IconMail aria-hidden="true" size={14} />} onClick={onWrite}>
          {letter?.status === 'failed' ? t('panel.result.letter.retry') : t('panel.result.letter.write')}
        </Button>
      ) : null}
    </Stack>
  );
}

/** A ready tailoring: match, honesty, the start of the tailored CV, downloads, letter, web app. */
export function TailoringResultView({ tailoring, writingLetter, onWriteLetter }: { tailoring: TailoringView; writingLetter: boolean; onWriteLetter: () => void }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const downloads = useDownloads(tailoring.id);
  const result = tailoring.result;
  if (result === null) return null;
  const covered = result.requirements.filter((r) => r.covered).length;

  return (
    <Stack gap="sm" data-testid="tailoring-result">
      <ScoreBar score={result.score} label={t('panel.result.score')} data-testid="match-score" />
      {tailoring.pageCount !== null || tailoring.targetPages !== null ? (
        <Group gap="xs" wrap="wrap" data-testid="page-length">
          {tailoring.pageCount !== null ? (
            <Badge
              variant={tailoring.targetPages !== null && tailoring.pageCount > tailoring.targetPages ? 'light' : 'default'}
              color={tailoring.targetPages !== null && tailoring.pageCount > tailoring.targetPages ? 'accent' : undefined}
              tt="none"
              data-testid="page-count"
            >
              {t('panel.result.pageCount', { count: tailoring.pageCount })}
            </Badge>
          ) : null}
          {tailoring.targetPages !== null ? (
            <Badge variant="default" tt="none" data-testid="target-pages">
              {t('panel.result.targetPages', { count: tailoring.targetPages })}
            </Badge>
          ) : null}
        </Group>
      ) : null}
      {result.requirements.length > 0 ? (
        <Stack gap={4}>
          <Text size="sm" fw={600} id="requirements-heading">
            {t('panel.result.coverage', { covered: String(covered), total: String(result.requirements.length) })}
          </Text>
          <List size="sm" spacing={2} center aria-labelledby="requirements-heading" data-testid="requirement-coverage">
            {result.requirements.map((r, index) => (
              <List.Item
                key={`${String(index)}-${r.requirement}`}
                icon={
                  <ThemeIcon size={18} radius="xl" variant="light" color={r.covered ? 'brand' : 'red'} aria-hidden="true">
                    {r.covered ? <IconCheck size={12} /> : <IconX size={12} />}
                  </ThemeIcon>
                }
              >
                <VisuallyHidden>{r.covered ? t('panel.result.covered') : t('panel.result.notCovered')}</VisuallyHidden>
                {r.requirement}
              </List.Item>
            ))}
          </List>
        </Stack>
      ) : null}
      <Keywords label={t('panel.result.gaps')} words={result.missingKeywords} color="red" data-testid="gaps" />
      <Alert color="brand" variant="light" icon={<IconShieldCheck aria-hidden="true" size={18} />} data-testid="honesty" role="note">
        {result.revertedChanges > 0 ? t('panel.result.reverted', { count: result.revertedChanges }) : t('panel.result.revertedNone')}
      </Alert>
      <Stack gap={4} data-testid="tailored-preview">
        <Title order={3} size="h6">
          {t('panel.result.preview')}
        </Title>
        {result.headline !== '' ? <Text fw={600}>{result.headline}</Text> : null}
        {result.summary !== '' ? (
          <Spoiler maxHeight={64} showLabel={t('panel.result.showMore')} hideLabel={t('panel.result.showLess')}>
            <Text size="sm">{result.summary}</Text>
          </Spoiler>
        ) : null}
        {result.highlights.length > 0 ? (
          <List size="sm" spacing={2} aria-label={t('panel.result.highlights')}>
            {result.highlights.map((highlight, index) => (
              <List.Item key={`${String(index)}-${highlight}`}>{highlight}</List.Item>
            ))}
          </List>
        ) : null}
      </Stack>
      <Group gap="xs" grow>
        <Button
          leftSection={<IconDownload aria-hidden="true" size={16} />}
          loading={downloads.busy === 'cv:pdf'}
          disabled={downloads.busy !== null}
          onClick={() => {
            downloads.download('cv', 'pdf');
          }}
        >
          {t('panel.result.downloadPdf')}
        </Button>
        <Button
          variant="default"
          leftSection={<IconDownload aria-hidden="true" size={16} />}
          loading={downloads.busy === 'cv:docx'}
          disabled={downloads.busy !== null}
          onClick={() => {
            downloads.download('cv', 'docx');
          }}
        >
          {t('panel.result.downloadDocx')}
        </Button>
      </Group>
      <CoverLetterRow tailoring={tailoring} writing={writingLetter} onWrite={onWriteLetter} downloads={downloads} />
      <div aria-live="polite">
        {downloads.done !== null ? (
          <Text size="sm" data-testid="download-done">
            {t('panel.result.downloaded', { filename: downloads.done })}
          </Text>
        ) : null}
      </div>
      {downloads.error !== null ? (
        <Alert color="red" variant="light" role="alert" data-testid="download-error">
          {errorText(downloads.error)}
        </Alert>
      ) : null}
      <Anchor href={tailoring.webUrl} target="_blank" rel="noopener noreferrer" size="sm" data-testid="open-web-app">
        <Group gap={4} component="span" wrap="nowrap">
          {t('panel.result.openWebApp')}
          <IconExternalLink aria-hidden="true" size={14} />
        </Group>
      </Anchor>
    </Stack>
  );
}
