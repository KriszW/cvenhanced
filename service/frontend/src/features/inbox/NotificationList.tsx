import { Anchor, Badge, Button, Group, Paper, Stack, Text, ThemeIcon } from '@mantine/core';
import { IconBell, IconCalendarDue, IconMessageQuestion } from '@tabler/icons-react';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useMarkRead } from './mutations';
import { useInbox, type InboxNotification } from './queries';
import { localLink, useNotificationText } from './text';

function TypeIcon({ type }: { type: string }) {
  const Icon = type === 'jobs.reminder.deadline' ? IconCalendarDue : type === 'jobs.reminder.follow_up' ? IconMessageQuestion : IconBell;
  return (
    <ThemeIcon variant="light" size="lg" radius="xl" aria-hidden>
      <Icon size={18} />
    </ThemeIcon>
  );
}

const NotificationRow = memo(function NotificationRow({ notification }: { notification: InboxNotification }) {
  const { t } = useTranslation('inbox');
  const { dateTime } = useFormatters();
  const text = useNotificationText()(notification);
  const markRead = useMarkRead();
  const unread = notification.read_at === null;
  const link = localLink(notification.link);
  const weight = unread ? 700 : 400;
  return (
    <Paper withBorder p="sm" component="li" aria-label={text}>
      <Group justify="space-between" align="flex-start" wrap="wrap" gap="sm">
        <Group align="flex-start" wrap="nowrap" gap="sm" style={{ flex: '1 1 18rem', minWidth: 0 }}>
          <TypeIcon type={notification.type} />
          <Stack gap={4} style={{ minWidth: 0 }}>
            {link ? (
              <Anchor
                component={Link}
                to={link}
                fw={weight}
                style={{ overflowWrap: 'anywhere' }}
                onClick={() => {
                  if (unread) markRead.mutate(notification.id);
                }}
              >
                {text}
              </Anchor>
            ) : (
              <Text fw={weight} style={{ overflowWrap: 'anywhere' }}>
                {text}
              </Text>
            )}
            <Group gap="xs" wrap="wrap">
              <Text size="xs" c="dimmed" component="span">
                {dateTime(notification.created_at)}
              </Text>
              {unread ? (
                <Badge size="xs" variant="light">
                  {t('list.unread')}
                </Badge>
              ) : null}
            </Group>
          </Stack>
        </Group>
        {unread ? (
          <Button
            size="xs"
            variant="default"
            loading={markRead.isPending}
            aria-label={t('markReadLabel', { text })}
            onClick={() => {
              markRead.mutate(notification.id);
            }}
          >
            {t('markRead')}
          </Button>
        ) : null}
      </Group>
      {markRead.isError ? <ErrorDisplay error={markRead.error} /> : null}
    </Paper>
  );
});

/** The notifications, newest first, a page at a time; loaded pages stay when the next one fails. */
export function NotificationList({ unreadOnly }: { unreadOnly: boolean }) {
  const { t } = useTranslation('inbox');
  const { t: tc } = useTranslation();
  const inbox = useInbox(unreadOnly);

  if (inbox.isPending) return <LoadingState />;
  if (inbox.isError && !inbox.data) {
    return <ErrorDisplay error={inbox.error} onRetry={() => void inbox.refetch()} />;
  }
  const items = inbox.data.pages.flatMap((page) => page.items);
  return (
    <Stack gap="sm">
      {items.length === 0 ? (
        <Text size="sm">{unreadOnly ? t('list.emptyUnread') : t('list.empty')}</Text>
      ) : (
        <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-label={t('list.label')}>
          {items.map((notification) => (
            <NotificationRow key={notification.id} notification={notification} />
          ))}
        </Stack>
      )}
      {inbox.isFetchNextPageError ? <ErrorDisplay error={inbox.error} onRetry={() => void inbox.fetchNextPage()} /> : null}
      {inbox.hasNextPage && !inbox.isFetchNextPageError ? (
        <Group>
          <Button variant="default" loading={inbox.isFetchingNextPage} onClick={() => void inbox.fetchNextPage()}>
            {tc('actions.loadMore')}
          </Button>
        </Group>
      ) : null}
    </Stack>
  );
}
