import { Anchor, Badge, Button, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useImports } from './queries';
import { SourceBadge, StatusBadge } from './StatusBadge';

type Summary = Schemas['CvImportSummary'];

const ImportRow = memo(function ImportRow({ item }: { item: Summary }) {
  const { t } = useTranslation('cv-import');
  const { dateTime } = useFormatters();
  const fromProfile = item.format === 'linkedin_profile';
  return (
    <Paper withBorder p="sm" component="li" aria-label={item.file_name}>
      <Group justify="space-between" align="flex-start" wrap="nowrap" gap="sm">
        <Stack gap={2} style={{ minWidth: 0 }}>
          <Anchor component={Link} to={`?import=${item.id}`} fw={600} style={{ overflowWrap: 'anywhere' }}>
            {item.file_name}
          </Anchor>
          <Group gap="sm" wrap="wrap">
            {fromProfile ? (
              <SourceBadge />
            ) : (
              <Text size="xs" c="dimmed">
                {t(`format.${item.format}`)}
              </Text>
            )}
            <Text size="xs" c="dimmed">
              {fromProfile ? t('list.sent', { time: dateTime(item.created_at) }) : t('list.uploaded', { time: dateTime(item.created_at) })}
            </Text>
            {item.flags > 0 ? (
              <Badge size="xs" variant="outline" color="gray">
                {t('list.flags', { count: item.flags })}
              </Badge>
            ) : null}
          </Group>
        </Stack>
        <StatusBadge status={item.status} />
      </Group>
    </Paper>
  );
});

/** The owner's earlier imports, newest first, a page at a time. */
export function ImportList() {
  const { t } = useTranslation('cv-import');
  const { t: tc } = useTranslation();
  const imports = useImports();
  let body;
  if (imports.isPending) {
    body = <LoadingState />;
  } else if (imports.isError && !imports.data) {
    body = <ErrorDisplay error={imports.error} onRetry={() => void imports.refetch()} />;
  } else {
    const items = imports.data.pages.flatMap((p) => p.items);
    body = (
      <Stack gap="sm">
        {items.length === 0 ? (
          <Text size="sm">{t('list.empty')}</Text>
        ) : (
          <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-label={t('list.label')}>
            {items.map((item) => (
              <ImportRow key={item.id} item={item} />
            ))}
          </Stack>
        )}
        {imports.isFetchNextPageError ? <ErrorDisplay error={imports.error} onRetry={() => void imports.fetchNextPage()} /> : null}
        {imports.hasNextPage && !imports.isFetchNextPageError ? (
          <Group>
            <Button variant="default" loading={imports.isFetchingNextPage} onClick={() => void imports.fetchNextPage()}>
              {tc('actions.loadMore')}
            </Button>
          </Group>
        ) : null}
      </Stack>
    );
  }
  return (
    <Stack gap="sm" component="section" aria-labelledby="import-list-title">
      <Title order={2} size="h4" id="import-list-title">
        {t('list.title')}
      </Title>
      {body}
    </Stack>
  );
}
