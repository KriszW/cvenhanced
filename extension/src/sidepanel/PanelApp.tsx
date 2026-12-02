import { ActionIcon, Container, Group, Stack, Title, Tooltip } from '@mantine/core';
import { IconSettings } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApplicationSection } from './ApplicationSection';
import { ConnectionFooter } from './ConnectionFooter';
import { CvSection } from './CvSection';
import { ListingDetails, ListingSection, type ListingMode } from './ListingSection';
import { ProfileSection } from './ProfileSection';
import { SentNotice } from './SentNotice';
import { useActiveTab } from './useActiveTab';
import { useAutofill } from './useAutofill';
import { useListing } from './useListing';
import { useProfile } from './useProfile';
import { useRemote } from './useRemote';
import { useSent } from './useSent';

const VIEW: ListingMode = { kind: 'view' };

/**
 * The side panel: what the extension did about an application sent in this tab (marked as
 * applied, or "Did you just apply?"), the listing (what the page holds, where it stands in
 * CVEnhanced), the CV section (the one-click tailoring and its downloads) and Application (filling
 * the form on the page) above the listing's details so their buttons are visible without
 * scrolling, and the connection. On a LinkedIn profile page the Profile section (importing the
 * owner's profile) takes the listing's place.
 */
export function PanelApp() {
  const { t } = useTranslation();
  const { tabId, ready } = useActiveTab();
  const shownTab = ready ? tabId : null;
  const profile = useProfile(shownTab);
  const onProfile = (profile.view?.page ?? null) !== null;
  const listingState = useListing(shownTab);
  const capture = onProfile ? null : (listingState.listing?.capture ?? null);
  const remote = useRemote(shownTab, capture);
  const autofill = useAutofill(shownTab, remote.data?.listing?.id ?? null);
  const sent = useSent(shownTab);
  // The edit or review mode belongs to the tab it was opened on.
  const [modeOf, setModeOf] = useState<{ tabId: number | null; mode: ListingMode }>({ tabId: null, mode: VIEW });
  const mode = modeOf.tabId === shownTab ? modeOf.mode : VIEW;
  const showFlow = capture !== null && mode.kind === 'view';

  return (
    <Container size="xs" px="sm" py="sm" component="main">
      <Stack gap="md">
        <Group justify="space-between" wrap="nowrap">
          <Title order={1} size="h3">
            {t('common.brand')}
          </Title>
          <Tooltip label={t('common.settings')}>
            <ActionIcon
              variant="subtle"
              size="lg"
              aria-label={t('common.settings')}
              onClick={() => {
                void chrome.runtime.openOptionsPage();
              }}
            >
              <IconSettings aria-hidden="true" size={20} />
            </ActionIcon>
          </Tooltip>
        </Group>
        <SentNotice sent={sent} />
        {onProfile ? (
          <ProfileSection profile={profile} />
        ) : (
          <ListingSection
            tabId={shownTab}
            tabReady={ready}
            state={listingState}
            remote={remote}
            mode={mode}
            onModeChange={(next) => {
              setModeOf({ tabId: shownTab, mode: next });
            }}
          />
        )}
        {showFlow ? <CvSection key={`${String(shownTab)}|${capture.url}`} capture={capture} remote={remote} /> : null}
        {shownTab !== null ? <ApplicationSection key={String(shownTab)} autofill={autofill} /> : null}
        {showFlow ? <ListingDetails capture={capture} /> : null}
        <ConnectionFooter />
      </Stack>
    </Container>
  );
}
