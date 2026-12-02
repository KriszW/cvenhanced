import { Alert, Anchor, Badge, Button, Group, List, Paper, Stack, Text, Title } from '@mantine/core';
import { IconFileImport, IconSend } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import type { ProfileSectionView } from '../shared/messages';
import { useErrorText } from '../shared/ui/app';
import type { Profile } from './useProfile';

/** One line of what was read: "Experience: 7 positions from the details page", with its notes. */
function SectionLine({ item }: { item: ProfileSectionView }) {
  const { t } = useTranslation();
  const section = t(`panel.profile.sections.${item.section}`);
  const items = t(`panel.profile.items.${item.section}`, { count: item.count });
  return (
    <List.Item>
      <Stack gap={2}>
        <Text size="sm">
          {item.from === 'details' ? t('panel.profile.fromDetails', { section, items }) : t('panel.profile.fromMain', { section, items })}
        </Text>
        {item.truncated ? (
          <Text size="xs" c="dimmed">
            {t('panel.profile.truncated')}
          </Text>
        ) : null}
        {item.skipped > 0 ? (
          <Text size="xs" c="dimmed">
            {t('panel.profile.skipped', { count: item.skipped })}
          </Text>
        ) : null}
      </Stack>
    </List.Item>
  );
}

/**
 * On a LinkedIn profile page the panel's first section: the guidance (own profile only, nothing is
 * read before the click), what this page is, what was read so far per section, "Read this page",
 * "Clear" and "Send to CVEnhanced", then the link to the import's review in the web app.
 */
export function ProfileSection({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const { view, busy } = profile;
  if (view?.page == null) return null;
  const { page, collected, sent, paired } = view;
  const hasRead = collected !== null && collected.sections.length > 0;
  const pageText =
    page.kind === 'main' ? t('panel.profile.pageMain') : t('panel.profile.pageDetails', { section: t(`panel.profile.sections.${page.kind}`) });
  const readThisPage = collected?.sections.some((s) => (page.kind === 'main' ? s.from === 'main' : s.section === page.kind && s.from === 'details')) === true;

  return (
    <Paper component="section" withBorder p="sm" aria-labelledby="profile-heading" aria-busy={busy !== null} data-testid="profile">
      <Stack gap="sm">
        <Title order={2} size="h4" id="profile-heading">
          {t('panel.profile.heading')}
        </Title>
        <Alert color="brand" variant="light" role="note" title={t('panel.profile.guidanceTitle')}>
          <Text size="sm">{t('panel.profile.guidance')}</Text>
        </Alert>
        <Badge variant="light" color="gray" tt="none" size="lg" data-testid="profile-page">
          {pageText}
        </Badge>
        <Group gap="xs">
          <Button
            leftSection={<IconFileImport aria-hidden="true" size={16} />}
            loading={busy === 'read'}
            disabled={busy !== null && busy !== 'read'}
            onClick={() => void profile.read()}
          >
            {readThisPage ? t('panel.profile.readAgain') : t('panel.profile.read')}
          </Button>
          {hasRead ? (
            <Button variant="default" loading={busy === 'clear'} disabled={busy !== null && busy !== 'clear'} onClick={() => void profile.clear()}>
              {t('panel.profile.clear')}
            </Button>
          ) : null}
        </Group>

        <Stack gap={4} data-testid="profile-collected">
          {hasRead ? (
            <>
              <Text size="sm" fw={600} id="profile-read-heading">
                {collected.name === null ? t('panel.profile.readTitle') : t('panel.profile.readName', { name: collected.name })}
              </Text>
              <List size="sm" spacing={4} aria-labelledby="profile-read-heading">
                {collected.sections.map((item) => (
                  <SectionLine key={item.section} item={item} />
                ))}
              </List>
            </>
          ) : (
            <Text size="sm" fs="italic">
              {t('panel.profile.nothingYet')}
            </Text>
          )}
        </Stack>

        {paired ? (
          <Stack gap={4}>
            <Group gap="xs">
              <Button
                variant={sent === null ? 'filled' : 'default'}
                leftSection={<IconSend aria-hidden="true" size={16} />}
                loading={busy === 'send'}
                disabled={!hasRead || (busy !== null && busy !== 'send')}
                onClick={() => void profile.send()}
              >
                {sent === null ? t('panel.profile.send') : t('panel.profile.sendAgain')}
              </Button>
            </Group>
            <Text size="xs" c="dimmed">
              {t('panel.profile.sendHint')}
            </Text>
          </Stack>
        ) : (
          <Group gap="xs">
            <Text size="sm">{t('panel.profile.needsPairing')}</Text>
            <Anchor
              component="button"
              type="button"
              size="sm"
              onClick={() => {
                void chrome.runtime.openOptionsPage();
              }}
            >
              {t('panel.profile.openSettings')}
            </Anchor>
          </Group>
        )}

        {sent !== null ? (
          <Alert color="brand" variant="light" data-testid="profile-sent">
            <Stack gap={4}>
              <Text size="sm">{t('panel.profile.sent')}</Text>
              <Anchor href={sent.reviewUrl} target="_blank" rel="noopener noreferrer" size="sm" c="inherit" underline="always" fw={600}>
                {t('panel.profile.review')}
              </Anchor>
            </Stack>
          </Alert>
        ) : null}

        {profile.actionError !== null ? (
          <Alert color="red" variant="light" role="alert">
            {errorText(profile.actionError.error)}
          </Alert>
        ) : null}
      </Stack>
    </Paper>
  );
}
