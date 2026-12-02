import { Anchor, Badge, Button, Group, Paper, Stack, Text } from '@mantine/core';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { listingPath, useListingDates } from './format';
import { useListings, type ListingFilter } from './queries';
import { StatusBadge } from './StatusBadge';

type Summary = Schemas['ListingSummary'];

const ListingRow = memo(function ListingRow({ listing }: { listing: Summary }) {
  const { t } = useTranslation('jobs');
  const dates = useListingDates();
  const title = listing.title || t('list.untitled');
  const place = [listing.company || t('list.noCompany'), listing.location, listing.workplace_type ? t(`workplace.${listing.workplace_type}`) : '']
    .filter(Boolean)
    .join(' · ');
  return (
    <Paper withBorder p="md" component="li" aria-label={title} className="cve-list-row">
      <Group justify="space-between" align="flex-start" wrap="nowrap" gap="sm">
        <Stack gap={4} style={{ minWidth: 0 }}>
          <Anchor component={Link} to={listingPath(listing.id)} fw={600} style={{ overflowWrap: 'anywhere' }}>
            {title}
          </Anchor>
          <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
            {place}
          </Text>
          <Group gap="md" wrap="wrap">
            <Text size="sm" c="dimmed">
              {t('list.saved', { date: dates.date(listing.created_at) })}
            </Text>
            {listing.applied_at ? (
              <Text size="sm" c="dimmed">
                {t('list.applied', { date: dates.date(listing.applied_at) })}
              </Text>
            ) : null}
            {listing.status_origin === 'extension_auto' ? (
              <Badge size="sm" variant="light" color="blue" tt="none" data-testid="listing-auto">
                {t('list.addedAutomatically')}
              </Badge>
            ) : null}
            {listing.deadline ? (
              <Text size="sm" c="dimmed">
                {t('list.deadline', { date: dates.day(listing.deadline) })}
              </Text>
            ) : null}
          </Group>
        </Stack>
        <StatusBadge status={listing.status} />
      </Group>
    </Paper>
  );
});

/** Listings of a filter, a page at a time; loaded pages stay when the next one fails. */
export function ListingList({ filter }: { filter: ListingFilter }) {
  const { t } = useTranslation('jobs');
  const { t: tc } = useTranslation();
  const listings = useListings(filter);

  if (listings.isPending) return <LoadingState />;
  if (listings.isError && !listings.data) {
    return <ErrorDisplay error={listings.error} onRetry={() => void listings.refetch()} />;
  }
  const items = listings.data.pages.flatMap((page) => page.items);
  const filtered = filter.q.trim() !== '' || filter.statuses.length > 0;

  return (
    <Stack gap="sm">
      {items.length === 0 ? (
        <Text size="sm">{filtered ? t('list.noMatch') : t('list.empty')}</Text>
      ) : (
        <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-label={t('list.label')}>
          {items.map((listing) => (
            <ListingRow key={listing.id} listing={listing} />
          ))}
        </Stack>
      )}
      {listings.isFetchNextPageError ? (
        <ErrorDisplay error={listings.error} onRetry={() => void listings.fetchNextPage()} />
      ) : null}
      {listings.hasNextPage && !listings.isFetchNextPageError ? (
        <Group>
          <Button variant="default" loading={listings.isFetchingNextPage} onClick={() => void listings.fetchNextPage()}>
            {tc('actions.loadMore')}
          </Button>
        </Group>
      ) : null}
    </Stack>
  );
}
