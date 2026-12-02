import { Button, Drawer, Group, Paper, Stack, Text } from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { IconHistoryOff } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { EmptyState } from '@/shared/ui/EmptyState';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { type Source, useRuns } from './queries';
import { RunSummary } from './RunSummary';
import classes from './SourcesPage.module.css';

interface RunHistoryProps {
  source: Source | null;
  onClose: () => void;
  now: number;
}

/** A source's runs, newest first, cursor paged in a non-banner Drawer. */
export function RunHistory({ source, onClose, now }: RunHistoryProps) {
  const { t } = useTranslation('sources');
  const phone = useMediaQuery('(max-width: 48em)', false, { getInitialValueInEffect: false });
  const size = phone ? '100%' : 'lg';
  const runs = useRuns(source?.key ?? null);
  const items = runs.data?.pages.flatMap((page) => page.items) ?? [];
  const firstPageFailed = runs.isError && !runs.isFetchNextPageError;

  return (
    <Drawer.Root opened={source !== null} onClose={onClose} position="right" size={size}>
      <Drawer.Overlay />
      <Drawer.Content>
        <Drawer.Header role="none" className={classes['drawerHeader']}>
          <Drawer.Title>{source === null ? t('history.open') : t('history.title', { name: source.name })}</Drawer.Title>
          <Drawer.CloseButton aria-label={t('history.close')} />
        </Drawer.Header>
        <Drawer.Body>
          {source !== null && runs.isPending ? <LoadingState /> : null}
          {firstPageFailed ? <ErrorDisplay error={runs.error} onRetry={() => void runs.refetch()} /> : null}
          {runs.data !== undefined && !firstPageFailed ? (
            <Stack gap="sm" pt="sm">
              {items.length === 0 ? (
                <EmptyState icon={IconHistoryOff} title={t('history.empty')} compact />
              ) : (
                <Stack
                  component="ul"
                  gap="xs"
                  p={0}
                  m={0}
                  className={classes['historyList']}
                  aria-label={t('history.listLabel')}
                >
                  {items.map((run) => (
                    <Paper component="li" key={run.id} withBorder p="md">
                      <RunSummary run={run} now={now} showTrigger />
                    </Paper>
                  ))}
                </Stack>
              )}
              {runs.isFetchNextPageError ? (
                <ErrorDisplay error={runs.error} onRetry={() => void runs.fetchNextPage()} />
              ) : null}
              {!runs.isFetchNextPageError &&
                (runs.hasNextPage ? (
                  <Group justify="center">
                    <Button
                      variant="default"
                      onClick={() => void runs.fetchNextPage()}
                      loading={runs.isFetchingNextPage}
                      loaderProps={{ 'aria-label': t('history.loadingMore') }}
                    >
                      {t('history.loadMore')}
                    </Button>
                  </Group>
                ) : (
                  items.length > 0 && (
                    <Text size="sm" c="dimmed" ta="center">
                      {t('history.allShown')}
                    </Text>
                  )
                ))}
            </Stack>
          ) : null}
        </Drawer.Body>
      </Drawer.Content>
    </Drawer.Root>
  );
}
