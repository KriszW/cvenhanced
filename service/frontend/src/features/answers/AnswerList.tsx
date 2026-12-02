import { Badge, Button, Group, Paper, Stack, Text } from '@mantine/core';
import { IconPencil, IconTrash } from '@tabler/icons-react';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { AppModal } from '@/shared/ui/AppModal';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { useLanguageName } from './hooks';
import { useRetireAnswer } from './mutations';
import { useAnswers, type Answer } from './queries';

const AnswerRow = memo(function AnswerRow({
  answer,
  onEdit,
  onRetire,
}: {
  answer: Answer;
  onEdit: (a: Answer) => void;
  onRetire: (a: Answer) => void;
}) {
  const { t } = useTranslation('answers');
  const { dateTime } = useFormatters();
  const languageName = useLanguageName();
  return (
    <Paper withBorder p="sm" component="li" aria-label={answer.question}>
      <Stack gap="xs">
        <Group justify="space-between" align="flex-start" wrap="nowrap" gap="sm">
          <Text fw={600} style={{ overflowWrap: 'anywhere' }}>
            {answer.question}
          </Text>
          <Group gap="xs" wrap="nowrap">
            <Button
              size="xs"
              variant="default"
              leftSection={<IconPencil size={14} aria-hidden />}
              aria-label={t('list.editLabel', { question: answer.question })}
              onClick={() => {
                onEdit(answer);
              }}
            >
              {t('list.edit')}
            </Button>
            <Button
              size="xs"
              variant="subtle"
              color="red"
              leftSection={<IconTrash size={14} aria-hidden />}
              aria-label={t('list.retireLabel', { question: answer.question })}
              onClick={() => {
                onRetire(answer);
              }}
            >
              {t('list.retire')}
            </Button>
          </Group>
        </Group>
        <Text size="sm" style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
          {answer.answer}
        </Text>
        <Group gap="xs" wrap="wrap">
          <Badge variant="light" color={answer.origin === 'learned' ? 'accent' : 'brand'}>
            {answer.origin === 'learned' ? t('list.learned') : t('list.manual')}
          </Badge>
          {answer.was_ai_draft ? (
            <Badge variant="outline" color="accent">
              {t('list.aiDraft')}
            </Badge>
          ) : null}
          <Badge variant="outline" color="gray">
            {answer.language ? languageName(answer.language) : t('list.anyLanguage')}
          </Badge>
          {answer.tags.map((tag) => (
            <Badge key={tag} variant="dot" color="gray">
              {tag}
            </Badge>
          ))}
        </Group>
        <Group gap="md" wrap="wrap">
          <Text size="xs" c="dimmed">
            {answer.times_used > 0 ? t('list.used', { count: answer.times_used }) : t('list.neverUsed')}
          </Text>
          {answer.last_used_at ? (
            <Text size="xs" c="dimmed">
              {t('list.lastUsed', { date: dateTime(answer.last_used_at) })}
            </Text>
          ) : null}
          {answer.source_host ? (
            <Text size="xs" c="dimmed">
              {t('list.learnedOn', { host: answer.source_host })}
            </Text>
          ) : null}
          <Text size="xs" c="dimmed">
            {t('list.updated', { date: dateTime(answer.updated_at) })}
          </Text>
        </Group>
      </Stack>
    </Paper>
  );
});

/** The confirmation before an answer leaves the library. */
function RetireDialog({ answer, onClose }: { answer: Answer | null; onClose: () => void }) {
  const { t } = useTranslation('answers');
  const { t: tc } = useTranslation();
  const retire = useRetireAnswer();
  return (
    <AppModal opened={answer !== null} onClose={onClose} title={t('retire.title')}>
      <Stack gap="sm">
        <Text size="sm">{t('retire.body', { question: answer?.question ?? '' })}</Text>
        {retire.error ? <ErrorDisplay error={retire.error} /> : null}
        <Group justify="flex-end" gap="sm">
          <Button variant="default" onClick={onClose}>
            {tc('actions.cancel')}
          </Button>
          <Button
            color="red"
            loading={retire.isPending}
            onClick={() => {
              if (!answer) return;
              retire.mutate(answer.id, {
                onSuccess: () => {
                  notify({ message: t('retire.done') });
                  onClose();
                },
              });
            }}
          >
            {t('retire.confirm')}
          </Button>
        </Group>
      </Stack>
    </AppModal>
  );
}

/** The saved answers matching `q`, a page at a time; loaded pages stay when the next one fails. */
export function AnswerList({ q, onEdit }: { q: string; onEdit: (a: Answer) => void }) {
  const { t } = useTranslation('answers');
  const { t: tc } = useTranslation();
  const answers = useAnswers(q);
  const [retiring, setRetiring] = useState<Answer | null>(null);

  if (answers.isPending) return <LoadingState />;
  if (answers.isError && !answers.data) {
    return <ErrorDisplay error={answers.error} onRetry={() => void answers.refetch()} />;
  }
  const items = answers.data.pages.flatMap((page) => page.items);
  return (
    <Stack gap="sm">
      {items.length === 0 ? (
        <Text size="sm">{q ? t('list.noMatch') : t('list.empty')}</Text>
      ) : (
        <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-label={t('list.label')}>
          {items.map((a) => (
            <AnswerRow key={a.id} answer={a} onEdit={onEdit} onRetire={setRetiring} />
          ))}
        </Stack>
      )}
      {answers.isFetchNextPageError ? <ErrorDisplay error={answers.error} onRetry={() => void answers.fetchNextPage()} /> : null}
      {answers.hasNextPage && !answers.isFetchNextPageError ? (
        <Group>
          <Button variant="default" loading={answers.isFetchingNextPage} onClick={() => void answers.fetchNextPage()}>
            {tc('actions.loadMore')}
          </Button>
        </Group>
      ) : null}
      <RetireDialog
        key={retiring?.id ?? 'none'}
        answer={retiring}
        onClose={() => {
          setRetiring(null);
        }}
      />
    </Stack>
  );
}
