import { Badge, Button, Group, Loader, Stack } from '@mantine/core';
import { IconBookmark, IconSend } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import type { ListingStatus } from '../shared/messages';
import { ActionError } from './notices';
import type { Remote } from './useRemote';

const STATUS_COLOURS: Record<ListingStatus, string> = {
  saved: 'brand',
  applied: 'blue',
  interviewing: 'accent',
  offer: 'brand',
  rejected: 'red',
  withdrawn: 'gray',
  archived: 'gray',
};

/**
 * Where the listing stands in CVEnhanced's tracker: not saved, saved, applied on a date, tailored;
 * and the two tracker actions, "Save listing" and "Mark as applied".
 */
export function TrackerRow({ remote }: { remote: Remote }) {
  const { t, i18n } = useTranslation();
  const { data } = remote;
  if (data === null) {
    return remote.loading ? <Loader size="xs" aria-label={t('panel.tracker.checking')} /> : null;
  }
  if (!data.paired) return null;
  const { listing } = data;
  const date = (value: string): string => new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium' }).format(Date.parse(value));
  const failed = remote.actionError !== null && (remote.actionError.action === 'save' || remote.actionError.action === 'apply') ? remote.actionError : null;

  return (
    <Stack gap={6} data-testid="listing-tracker">
      <Group gap="xs" aria-live="polite">
        {listing === null ? (
          <Badge variant="outline" color="gray" tt="none" data-testid="tracker-status">
            {t('panel.tracker.notSaved')}
          </Badge>
        ) : (
          <Badge variant="light" color={STATUS_COLOURS[listing.status]} tt="none" data-testid="tracker-status">
            {listing.status === 'applied' && listing.appliedAt !== null
              ? listing.statusOrigin === 'extension_auto'
                ? t('panel.tracker.appliedOnAuto', { date: date(listing.appliedAt) })
                : t('panel.tracker.appliedOn', { date: date(listing.appliedAt) })
              : t(`panel.tracker.status.${listing.status}`)}
          </Badge>
        )}
        {data.tailoring?.status === 'ready' ? (
          <Badge variant="light" color="brand" tt="none" data-testid="tracker-tailored">
            {t('panel.tracker.tailored')}
          </Badge>
        ) : null}
      </Group>
      {listing === null || listing.status === 'saved' ? (
        <Group gap="xs">
          {listing === null ? (
            <Button
              size="compact-sm"
              variant="default"
              leftSection={<IconBookmark aria-hidden="true" size={14} />}
              loading={remote.busy === 'save'}
              disabled={remote.busy !== null && remote.busy !== 'save'}
              onClick={() => void remote.save()}
            >
              {t('panel.tracker.save')}
            </Button>
          ) : null}
          <Button
            size="compact-sm"
            variant="default"
            leftSection={<IconSend aria-hidden="true" size={14} />}
            loading={remote.busy === 'apply'}
            disabled={remote.busy !== null && remote.busy !== 'apply'}
            onClick={() => void remote.markApplied()}
          >
            {t('panel.tracker.markApplied')}
          </Button>
        </Group>
      ) : null}
      {failed !== null ? <ActionError error={failed.error} backendUrl={data.backendUrl} purpose="tailor" /> : null}
    </Stack>
  );
}
