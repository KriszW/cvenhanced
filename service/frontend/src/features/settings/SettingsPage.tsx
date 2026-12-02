import { Button, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { IconBellRinging, IconPlugConnected, IconRadar2, IconSearch } from '@tabler/icons-react';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ExtensionSection } from './ExtensionSection';
import { ProfileSection } from './ProfileSection';
import { RemindersSection } from './RemindersSection';

function DiscoverySection() {
  const { t } = useTranslation('settings');
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="settings-discovery">
      <Title order={2} size="h3" id="settings-discovery">
        {t('discovery.title')}
      </Title>
      <Text size="sm" mb="md">
        {t('discovery.description')}
      </Text>
      <Group gap="sm" wrap="wrap">
        <Button component={Link} to="/discover" variant="light" leftSection={<IconSearch size={16} aria-hidden />}>
          {t('discovery.discover')}
        </Button>
        <Button component={Link} to="/search-profile" variant="default" leftSection={<IconRadar2 size={16} aria-hidden />}>
          {t('discovery.searchProfile')}
        </Button>
        <Button component={Link} to="/sources" variant="default" leftSection={<IconPlugConnected size={16} aria-hidden />}>
          {t('discovery.sources')}
        </Button>
        <Button component={Link} to="/alerts" variant="default" leftSection={<IconBellRinging size={16} aria-hidden />}>
          {t('discovery.alerts')}
        </Button>
      </Group>
    </Paper>
  );
}

export default function SettingsPage(): JSX.Element {
  const { t } = useTranslation('settings');
  return (
    <Stack gap="lg" maw={880}>
      <Title order={1}>{t('title')}</Title>
      <ProfileSection />
      <DiscoverySection />
      <RemindersSection />
      <ExtensionSection />
    </Stack>
  );
}
