import { Alert, Button, Group, Loader, Paper, Select, Stack, Text, Title } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { ListingCapture } from '../shared/listing';
import {
  CV_TEMPLATE_IDS,
  DEFAULT_TARGET_PAGES,
  TARGET_PAGE_OPTIONS,
  type CvTemplateId,
  type RemoteListing,
  type TailoringView,
} from '../shared/messages';
import { statusText, useErrorText } from '../shared/ui/app';
import { ActionError, AiNotConfigured, MainCvMissing } from './notices';
import { MatchPreviewCard, TailoringResultView } from './TailoringResult';
import type { Remote } from './useRemote';

/** The CV languages offered (the web app offers the same); any other comes from the listing. */
export const TAILORING_LANGUAGES = ['en', 'hu', 'de', 'fr', 'es', 'it', 'nl', 'pt', 'pl'] as const;
const LISTING_LANGUAGE = 'listing';
const MAIN_TEMPLATE = 'main';
const NO_PAGE_LIMIT = 'none';

function languageName(code: string, uiLanguage: string): string {
  try {
    return new Intl.DisplayNames([uiLanguage], { type: 'language' }).of(code) ?? code;
  } catch {
    return code;
  }
}

/** Language, template and target page length, and the one button. */
function TailorForm({
  capture,
  data,
  busy,
  onTailor,
  onCancel,
}: {
  capture: ListingCapture;
  data: RemoteListing;
  busy: boolean;
  onTailor: (language: string | null, templateId: CvTemplateId | null, targetPages: number | null) => void;
  onCancel: (() => void) | null;
}) {
  const { t, i18n } = useTranslation();
  const [language, setLanguage] = useState<string>(LISTING_LANGUAGE);
  const [template, setTemplate] = useState<string>(MAIN_TEMPLATE);
  const [targetPages, setTargetPages] = useState<string>(String(DEFAULT_TARGET_PAGES));
  const noAi = data.aiConfigured === false;
  const listingLanguage = capture.language;
  const languages = [
    {
      value: LISTING_LANGUAGE,
      label:
        listingLanguage === undefined
          ? t('panel.cv.languageListingUnknown')
          : t('panel.cv.languageListing', { language: languageName(listingLanguage, i18n.language) }),
    },
    ...TAILORING_LANGUAGES.map((code) => ({ value: code, label: languageName(code, i18n.language) })),
  ];
  const templates = [
    { value: MAIN_TEMPLATE, label: t('panel.cv.templateMain') },
    ...CV_TEMPLATE_IDS.map((id) => ({ value: id, label: t(`panel.cv.templates.${id}`) })),
  ];
  const pageOptions = [
    ...TARGET_PAGE_OPTIONS.map((count) => ({ value: String(count), label: t('panel.cv.pageOption', { count }) })),
    { value: NO_PAGE_LIMIT, label: t('panel.cv.noPageLimit') },
  ];

  return (
    <Stack gap="sm" data-testid="tailor-form">
      {noAi ? <AiNotConfigured backendUrl={data.backendUrl} purpose="tailor" /> : null}
      {data.matchPreview !== null ? <MatchPreviewCard preview={data.matchPreview} /> : null}
      {data.matchPreviewError === 'TAILORING_MAIN_CV_MISSING' ? <MainCvMissing backendUrl={data.backendUrl} /> : null}
      {!noAi ? (
        <Stack gap="xs">
          <Group gap="xs" grow align="flex-start">
            <Select
              size="xs"
              label={t('panel.cv.language')}
              data={languages}
              value={language}
              allowDeselect={false}
              onChange={(value) => {
                setLanguage(value ?? LISTING_LANGUAGE);
              }}
            />
            <Select
              size="xs"
              label={t('panel.cv.template')}
              data={templates}
              value={template}
              allowDeselect={false}
              onChange={(value) => {
                setTemplate(value ?? MAIN_TEMPLATE);
              }}
            />
          </Group>
          <Select
            size="xs"
            label={t('panel.cv.targetPages')}
            data={pageOptions}
            value={targetPages}
            allowDeselect={false}
            onChange={(value) => {
              setTargetPages(value ?? NO_PAGE_LIMIT);
            }}
          />
        </Stack>
      ) : null}
      <Button
        size="md"
        fullWidth
        leftSection={<IconSparkles aria-hidden="true" size={18} />}
        loading={busy}
        onClick={() => {
          const templateId = CV_TEMPLATE_IDS.find((id) => id === template) ?? null;
          const pages = TARGET_PAGE_OPTIONS.find((n) => String(n) === targetPages) ?? null;
          onTailor(language === LISTING_LANGUAGE ? null : language, templateId, pages);
        }}
      >
        {noAi ? (data.listing === null ? t('panel.cv.checkMatch') : t('panel.cv.checkMatchAgain')) : t('panel.cv.tailor')}
      </Button>
      <Text size="xs">{noAi ? t('panel.cv.checkMatchHint') : t('panel.cv.tailorHint')}</Text>
      {onCancel !== null ? (
        <Button variant="subtle" size="compact-sm" onClick={onCancel}>
          {t('panel.cv.cancel')}
        </Button>
      ) : null}
    </Stack>
  );
}

function TailorProgress({ status }: { status: 'starting' | 'pending' | 'running' }) {
  const { t } = useTranslation();
  return (
    <Stack gap="xs" role="status" data-testid="tailoring-progress">
      <Group gap="xs" wrap="nowrap">
        <Loader size="sm" aria-hidden="true" />
        <Text fw={600}>{t(`panel.cv.progress.${status}`)}</Text>
      </Group>
      <Text size="sm">{t('panel.cv.progressHint')}</Text>
    </Stack>
  );
}

function TailorFailed({ tailoring, onRetry, onOptions, busy }: { tailoring: TailoringView; onRetry: () => void; onOptions: () => void; busy: boolean }) {
  const { t } = useTranslation();
  return (
    <Stack gap="sm" data-testid="tailoring-failed">
      <Alert color="red" variant="light" title={t('panel.cv.failedTitle')}>
        {statusText(t, tailoring.errorCode ?? undefined)}
      </Alert>
      <Group gap="xs">
        <Button onClick={onRetry} loading={busy}>
          {t('panel.cv.retry')}
        </Button>
        <Button variant="default" onClick={onOptions} disabled={busy}>
          {t('panel.cv.changeOptions')}
        </Button>
      </Group>
    </Stack>
  );
}

/**
 * The one click (A-02, D-11): Tailor CV → progress (the worker follows it, also with the panel
 * closed) → the match, the honesty note, a preview, downloads, the cover letter and the web app.
 */
export function CvSection({ capture, remote }: { capture: ListingCapture; remote: Remote }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  // Shows the form again over a ready or failed tailoring ("Tailor again"), per tailoring.
  const [formOver, setFormOver] = useState<string | null>(null);
  const { data } = remote;
  const tailoring = data?.tailoring ?? null;
  const starting = remote.busy === 'tailor' || remote.busy === 'retry';
  const failedAction = remote.actionError !== null && remote.actionError.action !== 'save' && remote.actionError.action !== 'apply' ? remote.actionError : null;

  let body;
  if (data === null) {
    body =
      remote.error !== null ? (
        <Stack gap="xs">
          <Alert color="red" variant="light" role="alert" title={t('panel.cv.loadFailed')}>
            {errorText(remote.error)}
          </Alert>
          <Button variant="default" size="compact-sm" onClick={remote.reload}>
            {t('panel.cv.checkAgain')}
          </Button>
        </Stack>
      ) : (
        <Loader size="sm" aria-label={t('common.loading')} />
      );
  } else if (!data.paired) {
    body = (
      <Stack gap="xs">
        <Text size="sm">{t('panel.cv.notPaired')}</Text>
        <Button
          variant="default"
          size="compact-sm"
          onClick={() => {
            void chrome.runtime.openOptionsPage();
          }}
        >
          {t('panel.connection.openSettings')}
        </Button>
      </Stack>
    );
  } else if (remote.busy === 'tailor') {
    body = <TailorProgress status="starting" />;
  } else if (tailoring !== null && (tailoring.status === 'pending' || tailoring.status === 'running')) {
    body = <TailorProgress status={tailoring.status} />;
  } else if (tailoring?.status === 'failed' && formOver !== tailoring.id) {
    body = (
      <TailorFailed
        tailoring={tailoring}
        busy={remote.busy === 'retry'}
        onRetry={() => void remote.retry(tailoring.id)}
        onOptions={() => {
          setFormOver(tailoring.id);
        }}
      />
    );
  } else if (tailoring?.status === 'ready' && tailoring.result !== null && formOver !== tailoring.id) {
    body = (
      <Stack gap="sm">
        <TailoringResultView tailoring={tailoring} writingLetter={remote.busy === 'letter'} onWriteLetter={() => void remote.coverLetter(tailoring.id)} />
        <Button
          variant="subtle"
          size="compact-sm"
          onClick={() => {
            setFormOver(tailoring.id);
          }}
        >
          {t('panel.cv.again')}
        </Button>
      </Stack>
    );
  } else {
    body = (
      <TailorForm
        capture={capture}
        data={data}
        busy={starting}
        onTailor={(language, templateId, targetPages) => {
          void remote.tailor(language, templateId, targetPages).then((ok) => {
            if (ok) setFormOver(null);
          });
        }}
        onCancel={
          tailoring !== null && formOver === tailoring.id
            ? () => {
                setFormOver(null);
              }
            : null
        }
      />
    );
  }

  return (
    <Paper component="section" withBorder p="sm" aria-labelledby="cv-heading" data-section="cv" aria-busy={remote.busy !== null}>
      <Stack gap="sm">
        <Title order={2} size="h4" id="cv-heading">
          {t('panel.cv.heading')}
        </Title>
        {failedAction !== null && data !== null ? <ActionError error={failedAction.error} backendUrl={data.backendUrl} purpose="tailor" /> : null}
        {body}
      </Stack>
    </Paper>
  );
}
