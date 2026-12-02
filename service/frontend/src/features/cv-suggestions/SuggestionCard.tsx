import { Anchor, Badge, Button, Group, Paper, Stack, Text, Textarea } from '@mantine/core';
import { IconCheck, IconX } from '@tabler/icons-react';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import { fieldLabel, remainingPlaceholders } from './model';
import { useAcceptSuggestion, useDismissSuggestion } from './mutations';
import type { Suggestion } from './queries';

export interface SuggestionCardProps {
  item: Suggestion;
  runId: string;
  /** The entry it is about ("Position, Company"); empty for the personal details. */
  entry: string;
  /** The main CV revision the page shows (an accept names it). */
  revision: number;
}

/** One suggestion: what and why, the text now, an editable proposal, accept and dismiss. */
export const SuggestionCard = memo(function SuggestionCard({ item, runId, entry, revision }: SuggestionCardProps) {
  const { t } = useTranslation('cv-suggestions');
  const accept = useAcceptSuggestion();
  const dismiss = useDismissSuggestion();
  const [text, setText] = useState(item.proposed ?? item.original);
  const field = fieldLabel(item.field);
  const fieldText = field ? (field.key === 'highlight' ? t('fields.highlight', { number: field.number }) : t(`fields.${field.key}`)) : '';
  const where = [entry, fieldText].filter(Boolean).join(' · ');
  const message = t(`codes.${item.message_code}`);
  const left = remainingPlaceholders(item.proposed, text);
  const open = item.state === 'open';
  const conflict = isApiError(accept.error) && accept.error.statusName === 'CV_REVISION_CONFLICT';

  const onAccept = async () => {
    try {
      await accept.mutateAsync({ run: runId, n: item.n, text, revision });
      notify({ message: t('item.acceptedNotice') });
    } catch {
      // shown below from accept.error
    }
  };

  return (
    <Paper withBorder p="sm" component="article" aria-label={where ? `${message} ${where}` : message}>
      <Stack gap="xs">
        <Group gap="xs" wrap="wrap">
          <Badge size="sm" variant="light">
            {t(`kinds.${item.kind}`)}
          </Badge>
          {item.state === 'accepted' ? (
            <Badge size="sm" variant="light" color="brand">
              {t('item.accepted')}
            </Badge>
          ) : null}
          {item.state === 'dismissed' ? (
            <Badge size="sm" variant="light" color="gray">
              {t('item.dismissed')}
            </Badge>
          ) : null}
        </Group>
        <Text fw={600} size="sm">
          {message}
        </Text>
        {where ? (
          <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>
            {where}
          </Text>
        ) : null}
        {item.original ? (
          <Stack gap={2}>
            <Text size="xs" fw={600}>
              {t('item.now')}
            </Text>
            <Text
              size="sm"
              pl="xs"
              style={{ borderLeft: '3px solid var(--mantine-primary-color-filled)', overflowWrap: 'anywhere', whiteSpace: 'pre-line' }}
            >
              {item.original}
            </Text>
          </Stack>
        ) : null}
        {item.rationale ? (
          <Text size="sm">{t('item.rationale', { text: item.rationale })}</Text>
        ) : null}
        {open && item.applicable ? (
          <Stack gap="xs">
            <Textarea
              label={t('item.text')}
              description={item.proposed !== null ? t('item.proposalHint') : t('item.noProposal')}
              autosize
              minRows={2}
              maxRows={10}
              maxLength={2000}
              value={text}
              onChange={(e) => {
                setText(e.currentTarget.value);
                accept.reset();
              }}
            />
            {left.length > 0 ? <Text size="sm">{t('item.placeholders', { placeholders: left.join(', ') })}</Text> : null}
            {item.field.startsWith('/highlights/') && text.trim() === '' ? <Text size="sm">{t('item.removes')}</Text> : null}
          </Stack>
        ) : null}
        {item.state === 'accepted' && item.final_text ? (
          <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
            {item.final_text}
          </Text>
        ) : null}
        {conflict ? (
          <Text size="sm" role="alert">
            {t('item.conflict')}
          </Text>
        ) : null}
        {accept.error && !conflict ? <ErrorDisplay error={accept.error} /> : null}
        {dismiss.error ? <ErrorDisplay error={dismiss.error} /> : null}
        {open ? (
          <Group gap="xs">
            {item.applicable ? (
              <Button
                size="xs"
                leftSection={<IconCheck size={14} aria-hidden />}
                disabled={left.length > 0}
                loading={accept.isPending}
                onClick={() => void onAccept()}
              >
                {t('item.accept')}
              </Button>
            ) : (
              <Anchor component={Link} to="/cv" size="sm">
                {t('item.openEditor')}
              </Anchor>
            )}
            <Button
              size="xs"
              variant="default"
              leftSection={<IconX size={14} aria-hidden />}
              loading={dismiss.isPending}
              onClick={() => {
                dismiss.mutate({ run: runId, n: item.n });
              }}
            >
              {t('item.dismiss')}
            </Button>
          </Group>
        ) : null}
      </Stack>
    </Paper>
  );
});
