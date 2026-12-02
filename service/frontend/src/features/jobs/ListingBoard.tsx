import { Anchor, Button, Group, Paper, SimpleGrid, Stack, Text, Title } from '@mantine/core';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { listingPath } from './format';
import { MoveMenu } from './MoveMenu';
import { useListings, type ListingStatus } from './queries';
import { boardStatuses } from './status';

type Summary = Schemas['ListingSummary'];

const BoardCard = memo(function BoardCard({ listing, onError }: { listing: Summary; onError: (error: unknown) => void }) {
  const { t } = useTranslation('jobs');
  const title = listing.title || t('list.untitled');
  return (
    <Paper withBorder p="sm" component="li" aria-label={title}>
      <Stack gap={6}>
        <Anchor component={Link} to={listingPath(listing.id)} fw={600} size="sm" style={{ overflowWrap: 'anywhere' }}>
          {title}
        </Anchor>
        <Text size="xs" style={{ overflowWrap: 'anywhere' }}>
          {listing.company || t('list.noCompany')}
        </Text>
        <Group>
          <MoveMenu listingId={listing.id} title={title} status={listing.status} onError={onError} />
        </Group>
      </Stack>
    </Paper>
  );
});

function BoardColumn({ status, q, onError }: { status: ListingStatus; q: string; onError: (error: unknown) => void }) {
  const { t } = useTranslation('jobs');
  const { t: tc } = useTranslation();
  const listings = useListings({ statuses: [status], q });
  const headingId = `board-${status}`;
  const items = listings.data?.pages.flatMap((page) => page.items) ?? [];
  return (
    <Paper withBorder p="sm" component="section" aria-labelledby={headingId}>
      <Group justify="space-between" mb="sm" wrap="nowrap">
        <Title order={2} size="h5" id={headingId}>
          {t(`status.${status}`)}
        </Title>
        {listings.isSuccess && !listings.hasNextPage ? (
          <Text size="xs" c="dimmed">
            {t('board.count', { count: items.length })}
          </Text>
        ) : null}
      </Group>
      {listings.isPending ? <LoadingState /> : null}
      {listings.isError && !listings.data ? <ErrorDisplay error={listings.error} onRetry={() => void listings.refetch()} /> : null}
      {listings.isSuccess && items.length === 0 ? (
        <Text size="sm" c="dimmed">
          {t('board.empty')}
        </Text>
      ) : null}
      {items.length > 0 ? (
        <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-labelledby={headingId}>
          {items.map((listing) => (
            <BoardCard key={listing.id} listing={listing} onError={onError} />
          ))}
        </Stack>
      ) : null}
      {listings.hasNextPage ? (
        <Group mt="sm">
          <Button size="xs" variant="default" loading={listings.isFetchingNextPage} onClick={() => void listings.fetchNextPage()}>
            {tc('actions.loadMore')}
          </Button>
        </Group>
      ) : null}
    </Paper>
  );
}

/** The tracker as columns by status; a card moves with its "Move" menu (keyboard friendly). */
export function ListingBoard({ q }: { q: string }) {
  const { t } = useTranslation('jobs');
  const [moveError, setMoveError] = useState<unknown>(null);
  return (
    <Stack gap="sm">
      {moveError ? <ErrorDisplay error={moveError} /> : null}
      <SimpleGrid cols={{ base: 1, sm: 2, lg: 3 }} spacing="sm" aria-label={t('board.label')} component="section">
        {boardStatuses.map((status) => (
          <BoardColumn key={status} status={status} q={q} onError={setMoveError} />
        ))}
      </SimpleGrid>
      <Text size="xs" c="dimmed">
        {t('board.archivedHint')}
      </Text>
    </Stack>
  );
}
