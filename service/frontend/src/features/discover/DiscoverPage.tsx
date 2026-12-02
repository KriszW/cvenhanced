import { Button, Group, Stack, Text } from '@mantine/core';
import { IconChecks, IconInbox, IconSearchOff } from '@tabler/icons-react';
import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { useNow } from '@/shared/i18n/format';
import { EmptyState } from '@/shared/ui/EmptyState';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { PageHeader } from '@/shared/ui/PageHeader';
import classes from './DiscoverPage.module.css';
import { FilterBar } from './FilterBar';
import { activeFilterCount, OPENED_FROM_LIST, useListingsUrl } from './filters';
import { ListingDrawer } from './ListingDrawer';
import { ListingRow } from './ListingRow';
import { type ListingState, useMarkSeen, useSetListingState, useTrackDiscoverListing } from './mutations';
import { type Listing, useListings, useSources, useTechFacets } from './queries';

const SOURCES_PATH = '/sources';

export default function DiscoverPage() {
  const { t } = useTranslation('discover');
  const navigate = useNavigate();
  const { filters, setFilters, openId, detailHref, closeDetail } = useListingsUrl();
  const listings = useListings(filters);
  const sources = useSources();
  const facets = useTechFacets(filters.within);
  const now = useNow();
  const items = listings.data?.pages.flatMap((page) => page.items) ?? [];
  const firstPageFailed = listings.isError && !listings.isFetchNextPageError;
  const unseenIds = items.filter((l) => !l.seen).map((l) => l.id);
  const filtered = activeFilterCount(filters) > 0;

  const setState = useSetListingState();
  const markSeen = useMarkSeen();
  const track = useTrackDiscoverListing();
  const { mutate: mark } = setState;
  const onMark = useCallback(
    (listing: Listing, state: ListingState) => {
      mark({ id: listing.id, state, note: listing.note });
    },
    [mark],
  );
  const { mutate: trackListing } = track;
  const onTrack = useCallback(
    (id: string) => {
      trackListing(id, {
        onSuccess: (result) => {
          notify({ message: t(result.created ? 'action.trackedNew' : 'action.trackedExisting') });
          void navigate(`/jobs?listing=${result.jobs_listing_id}#tailor-cv`);
        },
      });
    },
    [trackListing, navigate, t],
  );
  const markingId = setState.isPending ? setState.variables.id : null;
  const trackingId = track.isPending ? track.variables : null;

  const sentinel = useRef<HTMLDivElement>(null);
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage } = listings;
  useEffect(() => {
    const node = sentinel.current;
    if (node === null || typeof IntersectionObserver === 'undefined') return;
    if (!hasNextPage || isFetchingNextPage || isFetchNextPageError) return;
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) void fetchNextPage();
    });
    observer.observe(node);
    return () => {
      observer.disconnect();
    };
  }, [hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage]);

  return (
    <Stack gap="lg">
      <PageHeader title={t('title')} description={t('description')} />

      <FilterBar filters={filters} onChange={setFilters} sources={sources.data} techFacets={facets.data} />

      {listings.isPending ? <LoadingState /> : null}

      {firstPageFailed ? <ErrorDisplay error={listings.error} onRetry={() => void listings.refetch()} /> : null}

      {listings.data !== undefined && !firstPageFailed ? (
        <Stack gap="sm">
          <div className={classes['summary']}>
            <div
              role="status"
              aria-live="polite"
              data-testid="listings-count"
              className={items.length === 0 ? classes['summaryEmpty'] : undefined}
            >
              {items.length === 0 ? (
                filtered ? (
                  <EmptyState icon={IconSearchOff} title={t('emptyFiltered')} hint={t('emptyFilteredHint')} />
                ) : (
                  <EmptyState
                    icon={IconInbox}
                    title={t('empty')}
                    action={
                      <Button component={Link} to={SOURCES_PATH} variant="light" size="sm">
                        {t('emptyAction')}
                      </Button>
                    }
                  />
                )
              ) : (
                <Text size="sm" c="dimmed">
                  {t('shown', { count: items.length })}
                </Text>
              )}
            </div>
            {items.length > 0 ? (
              <Button
                size="compact-sm"
                variant="subtle"
                color="gray"
                leftSection={<IconChecks size={16} aria-hidden />}
                title={t('markAllSeenHint')}
                disabled={unseenIds.length === 0}
                loading={markSeen.isPending}
                onClick={() => {
                  markSeen.mutate(unseenIds);
                }}
              >
                {t('markAllSeen')}
              </Button>
            ) : null}
          </div>
          {setState.isError ? <ErrorDisplay error={setState.error} /> : null}
          {markSeen.isError ? <ErrorDisplay error={markSeen.error} /> : null}
          {track.isError && openId === null ? <ErrorDisplay error={track.error} /> : null}
          {items.length > 0 ? (
            <ul className={classes['list']} aria-label={t('listLabel')}>
              {items.map((listing) => (
                <ListingRow
                  key={listing.id}
                  listing={listing}
                  now={now}
                  href={detailHref(listing.id)}
                  state={OPENED_FROM_LIST}
                  onMark={onMark}
                  marking={markingId === listing.id}
                  onTrack={onTrack}
                  tracking={trackingId === listing.id}
                />
              ))}
            </ul>
          ) : null}
          <div ref={sentinel} />
          {isFetchNextPageError ? <ErrorDisplay error={listings.error} onRetry={() => void fetchNextPage()} /> : null}
          {!isFetchNextPageError &&
            (hasNextPage ? (
              <Group justify="center">
                <Button
                  variant="default"
                  onClick={() => void fetchNextPage()}
                  loading={isFetchingNextPage}
                  loaderProps={{ 'aria-label': t('loadingMore') }}
                >
                  {t('loadMore')}
                </Button>
              </Group>
            ) : (
              items.length > 0 && (
                <Text size="sm" c="dimmed" ta="center">
                  {t('allShown')}
                </Text>
              )
            ))}
        </Stack>
      ) : null}

      <ListingDrawer
        id={openId}
        onClose={closeDetail}
        onTrack={onTrack}
        trackingId={trackingId}
        trackError={openId !== null ? track.error : null}
        sources={sources.data}
        now={now}
      />
    </Stack>
  );
}
