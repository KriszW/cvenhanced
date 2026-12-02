import { Alert, Button, Checkbox, Group, Loader, Paper, Select, Stack, Text, Title } from '@mantine/core';
import { IconPlayerPlay, IconShieldCheck } from '@tabler/icons-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useDate, useErrorCodeText } from '../hooks';
import {
  defaultQuestions,
  practiceCards,
  questionCategories,
  type InterviewPrep,
  type InterviewPrepFinding,
  type PracticeCard,
  type QuestionCategory,
} from '../interviewPrep';
import { isWorking, type Tailoring } from '../model';
import { useCreateInterviewPrep, useSavePrepChecklist } from '../mutations';
import { useAiConfigured, useInterviewPrep, useInterviewPrepVersions } from '../queries';
import { BasicPrepView, QuestionGroups, TextListSection } from './BasicPrep';
import { AiError, AiNotConfiguredNotice, StatusBadge } from './common';
import { Downloads } from './Downloads';
import { PracticeMode } from './PracticeMode';
import { PrepNotes } from './PrepNotes';

const counts = [6, 8, 10, 12, 15, 20] as const;

function isCategory(value: string): value is QuestionCategory {
  return (questionCategories as readonly string[]).includes(value);
}

function GenerateForm({ id, again, onCreated }: { id: string; again: boolean; onCreated: () => void }) {
  const { t } = useTranslation('tailoring');
  const create = useCreateInterviewPrep(id);
  const [focus, setFocus] = useState<QuestionCategory[]>([]);
  const [count, setCount] = useState<number>(defaultQuestions);
  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        create.mutate({ focus, count }, { onSuccess: onCreated });
      }}
    >
      <Stack gap="sm">
        <Checkbox.Group
          label={t('prep.focus')}
          description={t('prep.focusHint')}
          value={focus}
          onChange={(values) => {
            setFocus(values.filter(isCategory));
          }}
        >
          <Group gap="sm" mt="xs" wrap="wrap">
            {questionCategories.map((c) => (
              <Checkbox key={c} value={c} label={t(`prep.categories.${c}`)} />
            ))}
          </Group>
        </Checkbox.Group>
        <Select
          label={t('prep.count')}
          data={counts.map((n) => ({ value: String(n), label: String(n) }))}
          value={String(count)}
          allowDeselect={false}
          w={160}
          onChange={(value) => {
            if (value) setCount(Number(value));
          }}
        />
        {create.isError ? <AiError error={create.error} /> : null}
        <Group>
          <Button type="submit" variant={again ? 'default' : 'filled'} loading={create.isPending}>
            {again ? t('prep.generateNew') : t('prep.generate')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

function VersionPicker({ id, value, onChange }: { id: string; value: number | null; onChange: (version: number | null) => void }) {
  const { t } = useTranslation('tailoring');
  const date = useDate();
  const versions = useInterviewPrepVersions(id, true);
  const items = versions.data?.pages.flatMap((p) => p.items) ?? [];
  const latest = items[0]?.version;
  if (items.length < 2 || latest === undefined) return null;
  return (
    <Select
      label={t('prep.version')}
      w={280}
      mt="sm"
      allowDeselect={false}
      data={items.map((v) => ({
        value: String(v.version),
        label:
          v.status === 'ready'
            ? t('prep.versionItem', { version: v.version, date: date(v.created_at) })
            : t('prep.versionWorking', { version: v.version, status: t(`status.${v.status}`) }),
      }))}
      value={String(value ?? latest)}
      onChange={(next) => {
        const n = Number(next);
        onChange(next && n !== latest ? n : null);
      }}
    />
  );
}

function DroppedList({ findings }: { findings: readonly InterviewPrepFinding[] }) {
  const { t } = useTranslation('tailoring');
  return (
    <section aria-labelledby="prep-dropped">
      <Title order={3} size="h5" id="prep-dropped" mb="xs">
        {t('prep.droppedTitle')}
      </Title>
      <Stack component="ul" gap="sm" m={0} p={0} style={{ listStyle: 'none' }} aria-labelledby="prep-dropped">
        {findings.map((f, i) => (
          <li key={`${String(i)}-${f.field}`}>
            <Stack gap={2}>
              <Text size="sm" fw={600}>
                {t(`prep.rules.${f.rule}`)}
                {f.values.length > 0 ? ` ${t('honesty.values', { values: f.values.join(', ') })}` : ''}
              </Text>
              {f.question ? (
                <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>
                  {f.question}
                </Text>
              ) : null}
              <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
                {t('prep.dropped', { text: f.text })}
              </Text>
            </Stack>
          </li>
        ))}
      </Stack>
    </section>
  );
}

function Checklist({ tailoringId, prep }: { tailoringId: string; prep: InterviewPrep }) {
  const { t } = useTranslation('tailoring');
  const save = useSavePrepChecklist(tailoringId);
  const [checked, setChecked] = useState(() => prep.checklist.map((c) => c.checked));
  if (prep.checklist.length === 0) return null;
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="prep-checklist">
      <Title order={2} size="h4" id="prep-checklist" mb="xs">
        {t('prep.checklist')}
      </Title>
      <Text size="sm" c="dimmed" mb="sm">
        {t('prep.checklistHint')}
      </Text>
      <Stack component="ul" gap="xs" m={0} p={0} style={{ listStyle: 'none' }}>
        {prep.checklist.map((item, i) => (
          <li key={`${String(i)}-${item.text}`}>
            <Checkbox
              label={item.text}
              checked={checked[i] ?? false}
              onChange={() => {
                const next = checked.map((c, j) => (j === i ? !c : c));
                setChecked(next);
                save.mutate({ prep_id: prep.id, checked: next });
              }}
            />
          </li>
        ))}
      </Stack>
      {save.isError ? <ErrorDisplay error={save.error} /> : null}
    </Paper>
  );
}

function PrepView({ tailoring, prep }: { tailoring: Tailoring; prep: InterviewPrep }) {
  const { t } = useTranslation('tailoring');
  const [practice, setPractice] = useState(false);
  const [showDropped, setShowDropped] = useState(false);
  const cards = useMemo(() => practiceCards(prep, tailoring.source_document), [prep, tailoring.source_document]);
  const byId = useMemo(() => new Map(prep.questions.map((q) => [q.id, q])), [prep.questions]);
  const dropped = prep.honesty_report?.dropped ?? [];
  const notes = (card: PracticeCard) => {
    const q = card.questionId ? byId.get(card.questionId) : undefined;
    return q ? <PrepNotes tailoringId={tailoring.id} questionId={q.id} notes={q.notes} answerDraft={q.answer_draft} /> : null;
  };
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="prep-questions">
        <Stack gap="sm">
          <Group justify="space-between" align="flex-start" wrap="wrap" gap="xs">
            <Stack gap={2}>
              <Title order={2} size="h4" id="prep-questions">
                {t('prep.questionsTitle')}
              </Title>
              <Text size="sm" c="dimmed">
                {t('prep.questionCount', { count: prep.questions.length })}
              </Text>
            </Stack>
            <Button
              variant="light"
              leftSection={<IconPlayerPlay size={16} aria-hidden />}
              disabled={practice || cards.length === 0}
              onClick={() => {
                setPractice(true);
              }}
            >
              {t('prep.practice.start')}
            </Button>
          </Group>
          <Alert color={dropped.length > 0 ? 'accent' : 'brand'} variant="light" icon={<IconShieldCheck aria-hidden />}>
            <Group gap="sm" wrap="wrap">
              <Text size="sm">{dropped.length > 0 ? t('prep.honesty', { count: dropped.length }) : t('prep.honestyNone')}</Text>
              {dropped.length > 0 ? (
                <Button
                  size="compact-sm"
                  variant="subtle"
                  aria-expanded={showDropped}
                  onClick={() => {
                    setShowDropped((s) => !s);
                  }}
                >
                  {showDropped ? t('prep.hideHonesty') : t('prep.showHonesty')}
                </Button>
              ) : null}
            </Group>
          </Alert>
          {showDropped ? <DroppedList findings={dropped} /> : null}
          <Downloads id={tailoring.id} kind="prep" version={prep.version} />
        </Stack>
      </Paper>
      {practice ? (
        <PracticeMode
          cards={cards}
          extra={notes}
          onEnd={() => {
            setPractice(false);
          }}
        />
      ) : (
        <QuestionGroups cards={cards} extra={notes} id="prep-category" />
      )}
      <TextListSection id="prep-ask" title={t('prep.askThem')} items={prep.questions_to_ask_them} />
      <Checklist key={prep.id} tailoringId={tailoring.id} prep={prep} />
    </Stack>
  );
}

/**
 * The "Interview prep" tab: write a preparation (focus, count) and follow it; when ready the
 * questions by category with the owner's notes, practice mode, questions to ask, the checklist and
 * the downloads. Without AI the basic set built from the listing and the match stands in.
 */
export function InterviewPrepPanel({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const errorText = useErrorCodeText();
  const ai = useAiConfigured();
  const [version, setVersion] = useState<number | null>(null);
  const query = useInterviewPrep(tailoring.id, version);
  if (query.isPending || ai.isPending) return <LoadingState />;
  if (query.isError) return <ErrorDisplay error={query.error} onRetry={() => void query.refetch()} />;
  const { prep, version_count: versionCount } = query.data;
  const noAi = ai.data === false;
  const working = isWorking(prep?.status);
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="prep-title">
        <Group justify="space-between" mb="xs" wrap="wrap" gap="xs">
          <Title order={2} size="h4" id="prep-title">
            {t('prep.title')}
          </Title>
          {prep ? <StatusBadge status={prep.status} /> : null}
        </Group>
        <Text size="sm" mb="sm">
          {t('prep.intro')}
        </Text>
        {working ? (
          <Group gap="sm" role="status" mb="sm" wrap="nowrap" align="flex-start">
            <Loader size="sm" aria-hidden />
            <Stack gap={2}>
              <Text size="sm">{t('prep.working')}</Text>
              <Text size="xs" c="dimmed">
                {t('prep.workingHint')}
              </Text>
            </Stack>
          </Group>
        ) : null}
        {prep?.status === 'failed' ? (
          <Alert color="red" variant="light" mb="sm" title={t('prep.failed')}>
            <Text size="sm">{errorText(prep.error_code)}</Text>
          </Alert>
        ) : null}
        {noAi ? (
          prep ? (
            <Text size="sm">{t('prep.aiMissing')}</Text>
          ) : (
            <AiNotConfiguredNotice />
          )
        ) : null}
        {!noAi && !working ? (
          <GenerateForm
            id={tailoring.id}
            again={prep !== undefined}
            onCreated={() => {
              setVersion(null);
            }}
          />
        ) : null}
        {versionCount > 1 ? <VersionPicker id={tailoring.id} value={version} onChange={setVersion} /> : null}
      </Paper>
      {prep?.status === 'ready' ? <PrepView key={prep.id} tailoring={tailoring} prep={prep} /> : null}
      {noAi && !prep ? <BasicPrepView tailoring={tailoring} /> : null}
    </Stack>
  );
}
