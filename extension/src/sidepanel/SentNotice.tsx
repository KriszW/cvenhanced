import { Alert, Anchor, Button, Group, Stack, Text } from '@mantine/core';
import { IconArrowBackUp, IconCircleCheck } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { useErrorText } from '../shared/ui/app';
import type { Sent } from './useSent';

/**
 * The application the owner sent in this tab (A-09): "Marked as applied" with Undo and the
 * tracker, or "Did you just apply?" with Mark as applied and Not now. Shown also when the
 * browser's notifications are off: the panel opened later still says what happened.
 */
export function SentNotice({ sent }: { sent: Sent }) {
  const { t, i18n } = useTranslation();
  const errorText = useErrorText();
  const outcome = sent.data?.outcome ?? null;
  if (outcome === null) return null;
  const listing =
    outcome.title === '' ? t('panel.sent.untitled') : outcome.company === '' ? outcome.title : t('panel.sent.listingAtCompany', { title: outcome.title, company: outcome.company });
  const date = (value: string): string => new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium' }).format(Date.parse(value));
  const failed =
    sent.actionError !== null ? (
      <Text size="sm" fw={600} role="alert" data-testid="sent-error">
        {errorText(sent.actionError)}
      </Text>
    ) : null;

  if (outcome.kind === 'suggested') {
    return (
      <Alert
        color="accent"
        variant="light"
        role="status"
        title={t('panel.sent.suggestTitle')}
        withCloseButton
        closeButtonLabel={t('panel.sent.close')}
        onClose={sent.dismiss}
        data-testid="sent-suggestion"
      >
        <Stack gap={6}>
          <Text size="sm" fw={600}>
            {listing}
          </Text>
          <Text size="sm">{t('panel.sent.suggestHint')}</Text>
          {sent.data?.autoApplied === false ? <Text size="xs">{t('panel.sent.autoOff')}</Text> : null}
          <Group gap="xs">
            <Button size="compact-sm" leftSection={<IconCircleCheck aria-hidden="true" size={14} />} loading={sent.busy === 'accept'} onClick={sent.accept}>
              {t('panel.sent.markApplied')}
            </Button>
            <Button size="compact-sm" variant="default" disabled={sent.busy !== null} onClick={sent.dismiss}>
              {t('panel.sent.notNow')}
            </Button>
          </Group>
          {failed}
        </Stack>
      </Alert>
    );
  }

  return (
    <Alert
      color="brand"
      variant="light"
      role="status"
      title={outcome.undone ? t('panel.sent.undoneTitle') : t('panel.sent.markedTitle')}
      withCloseButton
      closeButtonLabel={t('panel.sent.close')}
      onClose={sent.dismiss}
      data-testid="sent-marked"
    >
      <Stack gap={6}>
        <Text size="sm" fw={600}>
          {listing}
        </Text>
        {outcome.undone ? (
          <Text size="sm">{t('panel.sent.undoneBody')}</Text>
        ) : (
          <Text size="sm" data-testid="sent-applied-on">
            {outcome.auto ? t('panel.sent.appliedOnAuto', { date: date(outcome.appliedAt) }) : t('panel.sent.appliedOn', { date: date(outcome.appliedAt) })}
          </Text>
        )}
        {outcome.minimal && !outcome.undone ? <Text size="sm">{t('panel.sent.minimal')}</Text> : null}
        <Group gap="sm">
          {!outcome.undone ? (
            <Button size="compact-sm" variant="default" leftSection={<IconArrowBackUp aria-hidden="true" size={14} />} loading={sent.busy === 'undo'} onClick={sent.undo}>
              {t('panel.sent.undo')}
            </Button>
          ) : null}
          <Anchor href={outcome.trackerUrl} target="_blank" rel="noopener noreferrer" size="sm" c="inherit" underline="always" fw={600}>
            {t('panel.sent.openTracker')}
          </Anchor>
        </Group>
        {failed}
      </Stack>
    </Alert>
  );
}
