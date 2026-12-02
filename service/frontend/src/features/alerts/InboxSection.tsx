import { Anchor, Badge, Button, Group, Paper, Stack, Text } from '@mantine/core';
import { IconBellOff, IconChecks } from '@tabler/icons-react';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useFormatters } from '@/shared/i18n/format';
import { EmptyState } from '@/shared/ui/EmptyState';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { SectionCard } from '@/shared/ui/SectionCard';
import classes from './AlertsPage.module.css';
import { usePlaceText, useResultText } from './format';
import { useMarkAllRead } from './mutations';
import { type InboxItem, useInbox } from './queries';

export function InboxSection() {
  const { t } = useTranslation('alerts');
  const inbox = useInbox();
  const markAll = useMarkAllRead();
  const f = useFormatters();
  const items = inbox.data?.pages.flatMap((page) => page.items) ?? [];
  const unread = inbox.data?.pages[0]?.unread_count ?? 0;
  const failedFirst = inbox.isError && !inbox.isFetchNextPageError;

  return (
    <SectionCard
      id="inbox-title"
      title={t('inbox.title')}
      badge={
        unread > 0 ? (
          <Badge data-testid="unread-count" variant="filled" tt="none">
            {t('inbox.unread', { formatted: f.number(unread) })}
          </Badge>
        ) : null
      }
      actions={
        <Button
          variant="subtle"
          color="gray"
          size="compact-sm"
          leftSection={<IconChecks size={16} aria-hidden />}
          onClick={() => {
            markAll.mutate();
          }}
          disabled={unread === 0}
          loading={markAll.isPending}
        >
          {t('inbox.markAllRead')}
        </Button>
      }
    >
      <Stack gap="sm">
        {markAll.isError ? (
          <ErrorDisplay
            error={markAll.error}
            onRetry={() => {
              markAll.mutate();
            }}
          />
        ) : null}

        {inbox.isPending ? <LoadingState /> : null}
        {failedFirst ? <ErrorDisplay error={inbox.error} onRetry={() => void inbox.refetch()} /> : null}

        {inbox.data !== undefined && !failedFirst ? (
          <>
            {items.length === 0 ? (
              <EmptyState icon={IconBellOff} title={t('inbox.empty')} compact />
            ) : (
              <ul className={classes['inboxList']} aria-label={t('inbox.title')}>
                {items.map((item) => (
                  <InboxRow key={item.id} item={item} />
                ))}
              </ul>
            )}
            {inbox.isFetchNextPageError ? (
              <ErrorDisplay error={inbox.error} onRetry={() => void inbox.fetchNextPage()} />
            ) : null}
            {inbox.isFetchNextPageError ? null : inbox.hasNextPage ? (
              <Group justify="center">
                <Button
                  variant="default"
                  onClick={() => void inbox.fetchNextPage()}
                  loading={inbox.isFetchingNextPage}
                  loaderProps={{ 'aria-label': t('inbox.loadingMore') }}
                >
                  {t('inbox.loadMore')}
                </Button>
              </Group>
            ) : (
              items.length > 0 && (
                <Text size="sm" c="dimmed" ta="center">
                  {t('inbox.allShown')}
                </Text>
              )
            )}
          </>
        ) : null}
      </Stack>
    </SectionCard>
  );
}

const deliveryColor: Record<InboxItem['deliveries'][number]['status'], string> = {
  pending: 'accent',
  sent: 'brand',
  failed: 'red',
  cancelled: 'gray',
};

const InboxRow = memo(function InboxRow({ item }: { item: InboxItem }) {
  const { t } = useTranslation('alerts');
  const f = useFormatters();
  const placeText = usePlaceText();
  const resultText = useResultText();
  const l = item.listing;
  const languages = l.required_languages.length > 0 ? f.list(l.required_languages.map((code) => f.language(code))) : '';
  const facts = [l.company, l.work_mode === 'unknown' ? '' : t(`filter.workMode.${l.work_mode}`), placeText(l), languages].filter(
    (s) => s !== '',
  );
  const factsLine = facts.join(' · ');

  return (
    <Paper component="li" withBorder className={classes['row']} data-testid="inbox-item" data-unread={!item.read}>
      <Stack gap={6}>
        <Group gap="xs" wrap="nowrap" align="flex-start" justify="space-between">
          <Anchor component={Link} to={item.link} fw={item.read ? 500 : 700} className={classes['title']}>
            {l.title}
          </Anchor>
          {!item.read ? (
            <Badge size="sm" variant="filled" className={classes['noShrink']}>
              {t('inbox.new')}
            </Badge>
          ) : null}
        </Group>
        <Text size="sm">{factsLine}</Text>
        {l.tech.length > 0 ? (
          <Text size="sm" c="dimmed">
            {f.list(l.tech)}
          </Text>
        ) : null}
        <Group gap="xs" wrap="wrap" justify="space-between">
          <Text size="xs" c="dimmed">
            <time dateTime={item.created_at}>{t('inbox.matchedAt', { time: f.dateTime(item.created_at) })}</time>
          </Text>
          <Group gap={4} wrap="wrap">
            {item.deliveries.map((d) => {
              const channel = d.channel === 'discord' ? t('inbox.channel.discord') : d.channel;
              const state = t(`inbox.state.${d.status}`);
              const reason = d.status !== 'sent' && d.last_error !== undefined ? resultText(d.last_error) : undefined;
              return (
                <Badge
                  key={d.channel}
                  size="sm"
                  variant="dot"
                  color={deliveryColor[d.status]}
                  tt="none"
                  classNames={{ root: classes['wrapBadge'], label: classes['wrapLabel'] }}
                >
                  {t('inbox.delivery', {
                    channel,
                    state: reason === undefined ? state : t('inbox.stateWithReason', { state, reason }),
                  })}
                </Badge>
              );
            })}
          </Group>
        </Group>
      </Stack>
    </Paper>
  );
});
