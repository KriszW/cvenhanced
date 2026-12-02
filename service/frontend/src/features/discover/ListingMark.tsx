import { Button, Group, Radio, Stack, Text, Textarea, Title } from '@mantine/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import classes from './DiscoverPage.module.css';
import { type ListingState, useSetListingState } from './mutations';
import type { ListingDetail } from './queries';

const STATES: readonly ListingState[] = ['none', 'saved', 'applied', 'dismissed'];
const toState = (value: string): ListingState => STATES.find((s) => s === value) ?? 'none';
export const MAX_NOTE = 500;

interface ListingMarkProps {
  listing: ListingDetail;
  now: number;
}

export function ListingMark({ listing, now }: ListingMarkProps) {
  const { t } = useTranslation('discover');
  const f = useFormatters();
  const setState = useSetListingState();
  const stored = listing.note ?? '';
  const [note, setNote] = useState(stored);
  const [noteSaved, setNoteSaved] = useState(false);

  return (
    <section aria-labelledby="discover-listing-mark" className={classes['mark']}>
      <Title order={3} size="h4" id="discover-listing-mark" mb="sm">
        {t('detail.mark.title')}
      </Title>
      <Stack gap="sm">
        <Radio.Group
          label={t('detail.mark.state')}
          value={listing.state}
          onChange={(value) => {
            setNoteSaved(false);
            setState.mutate({ id: listing.id, state: toState(value), note: stored });
          }}
        >
          <Group gap="lg" mt={6}>
            {STATES.map((s) => (
              <Radio key={s} value={s} label={t(`state.${s}`)} disabled={setState.isPending} />
            ))}
          </Group>
        </Radio.Group>
        {listing.state_set_at !== undefined ? (
          <Text size="sm" c="dimmed" data-testid="mark-set-at">
            <time dateTime={listing.state_set_at} title={f.dateTime(listing.state_set_at)}>
              {t('detail.mark.setAt', { relative: f.relative(listing.state_set_at, now) })}
            </time>
          </Text>
        ) : null}
        <form
          onSubmit={(event) => {
            event.preventDefault();
            setNoteSaved(false);
            setState.mutate(
              { id: listing.id, state: listing.state, note: note.trim() },
              {
                onSuccess: () => {
                  setNoteSaved(true);
                },
              },
            );
          }}
        >
          <Stack gap="xs">
            <Textarea
              label={t('detail.mark.note')}
              placeholder={t('detail.mark.notePlaceholder')}
              value={note}
              maxLength={MAX_NOTE}
              rows={3}
              onChange={(e) => {
                setNote(e.currentTarget.value);
                setNoteSaved(false);
              }}
            />
            <Group gap="sm">
              <Button type="submit" size="xs" variant="light" loading={setState.isPending} disabled={note.trim() === stored}>
                {t('detail.mark.saveNote')}
              </Button>
              <Text size="sm" c="dimmed" role="status" aria-live="polite">
                {noteSaved ? t('detail.mark.noteSaved') : ''}
              </Text>
            </Group>
          </Stack>
        </form>
        {setState.isError ? <ErrorDisplay error={setState.error} /> : null}
      </Stack>
    </section>
  );
}
