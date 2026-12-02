import { SimpleGrid, Stack } from '@mantine/core';
import { IconPlugConnectedX } from '@tabler/icons-react';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters, useNow } from '@/shared/i18n/format';
import { EmptyState } from '@/shared/ui/EmptyState';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { PageHeader } from '@/shared/ui/PageHeader';
import { StatTile } from '@/shared/ui/StatTile';
import { healthOf, needsAttention } from './health';
import { type Source, useSources } from './queries';
import { RunHistory } from './RunHistory';
import { SourceCard } from './SourceCard';
import classes from './SourcesPage.module.css';

export default function SourcesPage() {
  const { t } = useTranslation('sources');
  const sources = useSources();
  const now = useNow(15_000);
  const [historyKey, setHistoryKey] = useState<string | null>(null);
  const openHistory = useCallback((key: string) => {
    setHistoryKey(key);
  }, []);
  const historySource = sources.data?.items.find((s) => s.key === historyKey) ?? null;

  return (
    <Stack gap="lg">
      <PageHeader title={t('title')} description={t('description')} />

      {sources.isPending ? <LoadingState /> : null}
      {sources.isError ? <ErrorDisplay error={sources.error} onRetry={() => void sources.refetch()} /> : null}
      {sources.isSuccess
        ? sources.data.items.length === 0
          ? <EmptyState icon={IconPlugConnectedX} title={t('empty')} />
          : (
            <>
              <Summary items={sources.data.items} />
              <SimpleGrid
                component="ul"
                cols={{ base: 1, md: 2, xl: 3 }}
                spacing="md"
                className={classes['list']}
                aria-label={t('listLabel')}
              >
                {sources.data.items.map((source) => (
                  <SourceCard key={source.key} source={source} now={now} onHistory={openHistory} />
                ))}
              </SimpleGrid>
            </>
          )
        : null}

      <RunHistory
        source={historySource}
        onClose={() => {
          setHistoryKey(null);
        }}
        now={now}
      />
    </Stack>
  );
}

function Summary({ items }: { items: readonly Source[] }) {
  const { t } = useTranslation('sources');
  const f = useFormatters();
  const health = items.map(healthOf);
  const on = items.filter((s) => s.enabled).length;
  const ok = health.filter((h) => h === 'ok').length;
  const attention = health.filter(needsAttention).length;
  const attentionColor = attention > 0 ? 'red' : 'gray';
  const recent = items.reduce((sum, s) => sum + s.listings_last_72h, 0);
  return (
    <section aria-label={t('summary.label')} className={classes['summary']} data-testid="sources-summary">
      <StatTile label={t('summary.on')} value={t('summary.ofTotal', { on: f.number(on), total: f.number(items.length) })} />
      <StatTile label={t('summary.ok')} value={f.number(ok)} color="brand" />
      <StatTile
        label={t('summary.attention')}
        value={f.number(attention)}
        color={attentionColor}
        data-testid="sources-attention"
      />
      <StatTile label={t('summary.recent')} value={f.number(recent)} />
    </section>
  );
}
