import { Anchor, Button, Group, SegmentedControl, Stack, Text, Title } from '@mantine/core';
import { IconChecks } from '@tabler/icons-react';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import { useMarkAllRead } from './mutations';
import { NotificationList } from './NotificationList';
import { useUnreadCount } from './queries';

const filters = ['all', 'unread'] as const;

/**
 * The inbox: every notification, newest first (?filter=unread for the unread ones), each written
 * in the interface language and linking to the listing it is about; mark one or all read.
 */
export default function InboxPage(): JSX.Element {
  const { t } = useTranslation('inbox');
  const [params, setParams] = useSearchParams();
  const unreadOnly = params.get('filter') === 'unread';
  const unread = useUnreadCount();
  const markAll = useMarkAllRead();
  const count = unread.data?.count ?? 0;
  const setFilter = (value: string) => {
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (value === 'unread') next.set('filter', value);
        else next.delete('filter');
        return next;
      },
      { replace: true },
    );
  };

  return (
    <Stack gap="lg" maw={880}>
      <Group justify="space-between" align="flex-start" wrap="wrap" gap="sm">
        <div>
          <Title order={1}>{t('title')}</Title>
          <Text mt="xs">{t('intro')}</Text>
        </div>
        <Button
          variant="default"
          leftSection={<IconChecks size={16} aria-hidden />}
          disabled={count === 0}
          loading={markAll.isPending}
          onClick={() => {
            markAll.mutate(undefined, {
              onSuccess: () => {
                notify({ message: t('allRead') });
              },
            });
          }}
        >
          {t('markAllRead')}
        </Button>
      </Group>
      {markAll.isError ? <ErrorDisplay error={markAll.error} /> : null}
      <Group justify="space-between" align="center" wrap="wrap" gap="sm">
        <SegmentedControl
          aria-label={t('filter.label')}
          data={filters.map((value) => ({ value, label: t(`filter.${value}`) }))}
          value={unreadOnly ? 'unread' : 'all'}
          onChange={setFilter}
        />
        <Group gap={4} wrap="wrap">
          <Text size="sm">{t('settingsHint')}</Text>
          <Anchor component={Link} to="/settings#settings-reminders" size="sm">
            {t('openSettings')}
          </Anchor>
        </Group>
      </Group>
      <NotificationList unreadOnly={unreadOnly} />
    </Stack>
  );
}
