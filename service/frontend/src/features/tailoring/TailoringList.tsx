import { Anchor, Button, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { StatusBadge } from './components/common';
import { useDate, useLanguageName } from './hooks';
import { tailoringPath, type TailoringSummary } from './model';
import { useTailorings } from './queries';

const Row = memo(function Row({ item }: { item: TailoringSummary }) {
  const { t } = useTranslation('tailoring');
  const date = useDate();
  const languageName = useLanguageName();
  const title = item.listing_title || t('list.untitled');
  const facts = [item.listing_company, languageName(item.language), t(`templates.${item.template_id}`)].filter(Boolean).join(' · ');
  return (
    <Paper withBorder p="md" component="li" aria-label={title} className="cve-list-row">
      <Group justify="space-between" align="flex-start" wrap="nowrap" gap="sm">
        <Stack gap={4} style={{ minWidth: 0 }}>
          <Anchor component={Link} to={tailoringPath(item.id)} fw={600} style={{ overflowWrap: 'anywhere' }}>
            {title}
          </Anchor>
          <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
            {facts}
          </Text>
          <Group gap="md" wrap="wrap">
            <Text size="sm" c="dimmed">
              {t('list.made', { date: date(item.created_at) })}
            </Text>
            {item.score !== undefined ? (
              <Text size="sm" c="dimmed">
                {t('list.score', { score: item.score })}
              </Text>
            ) : null}
            {item.reverted_changes > 0 ? (
              <Text size="sm" c="dimmed">
                {t('list.reverted', { count: item.reverted_changes })}
              </Text>
            ) : null}
          </Group>
        </Stack>
        <StatusBadge status={item.status} />
      </Group>
    </Paper>
  );
});

/** Every tailoring, newest first, a page at a time; loaded pages stay when the next one fails. */
export function TailoringList() {
  const { t } = useTranslation('tailoring');
  const { t: tc } = useTranslation();
  const list = useTailorings();
  return (
    <Stack gap="lg">
      <div>
        <Title order={1}>{t('title')}</Title>
        <Text mt="xs">{t('intro')}</Text>
      </div>
      {list.isPending ? <LoadingState /> : null}
      {list.isError && !list.data ? <ErrorDisplay error={list.error} onRetry={() => void list.refetch()} /> : null}
      {list.data ? (
        (() => {
          const items = list.data.pages.flatMap((p) => p.items);
          return (
            <Stack gap="sm">
              {items.length === 0 ? (
                <Stack gap="xs">
                  <Text size="sm">{t('list.empty')}</Text>
                  <Anchor component={Link} to="/jobs" size="sm">
                    {t('list.openJobs')}
                  </Anchor>
                </Stack>
              ) : (
                <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-label={t('list.label')}>
                  {items.map((item) => (
                    <Row key={item.id} item={item} />
                  ))}
                </Stack>
              )}
              {list.isFetchNextPageError ? <ErrorDisplay error={list.error} onRetry={() => void list.fetchNextPage()} /> : null}
              {list.hasNextPage && !list.isFetchNextPageError ? (
                <Group>
                  <Button variant="default" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
                    {tc('actions.loadMore')}
                  </Button>
                </Group>
              ) : null}
            </Stack>
          );
        })()
      ) : null}
    </Stack>
  );
}
