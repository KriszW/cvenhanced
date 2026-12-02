import { Button, Drawer, Group, Stack, Text } from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { IconSparkles } from '@tabler/icons-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import classes from './DiscoverPage.module.css';
import { ListingDetailView } from './ListingDetail';
import { ListingMark } from './ListingMark';
import { useMarkSeen } from './mutations';
import { type Source, useListing } from './queries';

interface ListingDrawerProps {
  id: string | null;
  onClose: () => void;
  onTrack: (id: string) => void;
  trackingId: string | null;
  trackError: unknown;
  sources: readonly Source[] | undefined;
  now: number;
}

/** Detail drawer (non-banner Header) for one discovered listing with one-click Track / Tailor CV. */
export function ListingDrawer({ id, onClose, onTrack, trackingId, trackError, sources, now }: ListingDrawerProps) {
  const { t } = useTranslation('discover');
  const phone = useMediaQuery('(max-width: 48em)', false, { getInitialValueInEffect: false });
  const size = phone ? '100%' : 'xl';
  const listing = useListing(id);
  const { mutate: markSeen } = useMarkSeen();
  const asked = useRef<string | null>(null);
  const unseenId = listing.isSuccess && !listing.data.seen ? listing.data.id : null;
  useEffect(() => {
    if (unseenId === null || asked.current === unseenId) return;
    asked.current = unseenId;
    markSeen([unseenId]);
  }, [unseenId, markSeen]);
  useEffect(() => {
    if (id === null) asked.current = null;
  }, [id]);

  return (
    <Drawer.Root opened={id !== null} onClose={onClose} position="right" size={size} data-testid="listing-detail">
      <Drawer.Overlay />
      <Drawer.Content>
        <Drawer.Header role="none" className={classes['drawerHeader']}>
          <Drawer.Title className={classes['drawerTitle']}>{listing.data?.title ?? t('detail.label')}</Drawer.Title>
          <Drawer.CloseButton aria-label={phone ? t('detail.back') : t('detail.close')} />
        </Drawer.Header>
        <Drawer.Body>
          {listing.isPending && id !== null ? <LoadingState /> : null}
          {listing.isError ? <ErrorDisplay error={listing.error} onRetry={() => void listing.refetch()} /> : null}
          {listing.isSuccess ? (
            <Stack gap="lg" pt="sm">
              <Group justify="space-between" align="center" gap="sm" wrap="wrap">
                <Text size="lg" fw={500} c="dimmed">
                  {listing.data.company}
                </Text>
                <Button
                  leftSection={<IconSparkles size={16} aria-hidden />}
                  loading={trackingId === listing.data.id}
                  onClick={() => {
                    onTrack(listing.data.id);
                  }}
                  data-testid="track-listing-drawer"
                >
                  {t('action.trackTailor')}
                </Button>
              </Group>
              {trackError ? <ErrorDisplay error={trackError} /> : null}
              <ListingMark key={listing.data.id} listing={listing.data} now={now} />
              <ListingDetailView listing={listing.data} sources={sources} now={now} />
            </Stack>
          ) : null}
        </Drawer.Body>
      </Drawer.Content>
    </Drawer.Root>
  );
}
