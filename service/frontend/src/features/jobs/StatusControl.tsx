import { Button, Group, Paper, Select, Stack, Text, TextInput, Timeline, Title } from '@mantine/core';
import { IconArchiveOff, IconCircleCheck } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import { statusTime, today, useListingDates } from './format';
import { useChangeStatus } from './mutations';
import type { ListingStatus } from './queries';
import { isListingStatus, listingStatuses, originNote } from './status';
import { StatusBadge } from './StatusBadge';

/** Moves the listing in the tracker; an archived listing offers only "restore". */
export function StatusControl({ listing }: { listing: Schemas['Listing'] }) {
  const { t } = useTranslation('jobs');
  const change = useChangeStatus();
  const archived = listing.status === 'archived';
  const targets = listingStatuses.filter((s) => s !== listing.status);
  const [target, setTarget] = useState<ListingStatus | null>(null);
  const [day, setDay] = useState('');
  const [dayError, setDayError] = useState<string | null>(null);
  const options = targets.map((s) => ({ value: s, label: t(`status.${s}`) }));

  const submit = () => {
    if (!target) return;
    if (day !== '' && day > today()) {
      setDayError(t('statusChange.futureDate'));
      return;
    }
    setDayError(null);
    const at = statusTime(day);
    change.mutate(
      { id: listing.id, status: target, ...(at ? { at } : {}), ...(archived ? { restore: true } : {}) },
      {
        onSuccess: () => {
          notify({ message: t('statusChange.done', { status: t(`status.${target}`) }) });
          setTarget(null);
          setDay('');
        },
      },
    );
  };

  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-status">
      <Group justify="space-between" mb="sm" wrap="nowrap">
        <Title order={2} size="h4" id="listing-status">
          {archived ? t('statusChange.restoreTitle') : t('statusChange.title')}
        </Title>
        <StatusBadge status={listing.status} />
      </Group>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
        noValidate
      >
        <Stack gap="sm">
          {archived ? <Text size="sm">{t('statusChange.archivedNote')}</Text> : null}
          <Select
            label={t('statusChange.to')}
            data={options}
            value={target}
            onChange={(value) => {
              setTarget(isListingStatus(value) ? value : null);
            }}
          />
          <TextInput
            type="date"
            label={t('statusChange.when')}
            description={t('statusChange.whenHint')}
            value={day}
            max={today()}
            onChange={(event) => {
              setDay(event.currentTarget.value);
            }}
            error={dayError}
          />
          {change.isError ? <ErrorDisplay error={change.error} /> : null}
          <Group>
            <Button
              type="submit"
              disabled={!target}
              loading={change.isPending}
              leftSection={archived ? <IconArchiveOff size={16} aria-hidden /> : <IconCircleCheck size={16} aria-hidden />}
            >
              {archived ? t('statusChange.restore') : t('statusChange.save')}
            </Button>
          </Group>
        </Stack>
      </form>
    </Paper>
  );
}

/** Every status change, oldest first, with who made it when the extension did. */
export function StatusHistory({ history }: { history: Schemas['ListingStatusChange'][] }) {
  const { t } = useTranslation('jobs');
  const dates = useListingDates();
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-history">
      <Title order={2} size="h4" id="listing-history" mb="sm">
        {t('history.title')}
      </Title>
      <Timeline active={history.length - 1} bulletSize={14} lineWidth={2}>
        {history.map((entry) => {
          const note = originNote(entry.origin);
          return (
            <Timeline.Item
              key={`${entry.recorded_at}-${entry.to_status}`}
              title={
                entry.from_status
                  ? t('history.moved', { from: t(`status.${entry.from_status}`), to: t(`status.${entry.to_status}`) })
                  : t('history.saved')
              }
            >
              <Text size="sm">{dates.dateTime(entry.at)}</Text>
              {note !== null ? (
                <Text size="xs" data-testid="history-origin">
                  {t(note)}
                </Text>
              ) : null}
              {entry.at !== entry.recorded_at ? (
                <Text size="xs" c="dimmed">
                  {t('history.recorded', { date: dates.dateTime(entry.recorded_at) })}
                </Text>
              ) : null}
            </Timeline.Item>
          );
        })}
      </Timeline>
    </Paper>
  );
}
