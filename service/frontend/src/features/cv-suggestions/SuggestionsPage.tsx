import { Alert, Anchor, Button, Group, Loader, Paper, Stack, Text, Title } from '@mantine/core';
import { IconSparkles, IconWand } from '@tabler/icons-react';
import { useMemo, type JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { isStatusName } from '@/shared/api/statusNames';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { bySection, itemLabels } from './model';
import { useRunAnalysis } from './mutations';
import { useCurrentCv, useLatestRun, type Run, type Suggestion } from './queries';
import { SuggestionCard } from './SuggestionCard';

function AiStatus({ run }: { run: Run }) {
  const { t } = useTranslation('cv-suggestions');
  const { t: te } = useTranslation('errors');
  switch (run.ai_status) {
    case 'pending':
      return (
        <Paper withBorder p="sm" role="status" aria-live="polite">
          <Group gap="sm" wrap="nowrap">
            <Loader size="sm" aria-hidden />
            <Text size="sm">{t('pending')}</Text>
          </Group>
        </Paper>
      );
    case 'not_configured':
      return (
        <Alert color="accent" variant="light" title={t('ai.notConfiguredTitle')} icon={<IconSparkles aria-hidden />}>
          <Stack gap={4}>
            <Text size="sm">{t('ai.notConfigured')}</Text>
            <Anchor component={Link} to="/about" size="sm">
              {t('ai.openAbout')}
            </Anchor>
          </Stack>
        </Alert>
      );
    case 'failed':
      return (
        <Alert color="red" variant="light" title={t('ai.failedTitle')}>
          <Text size="sm">{isStatusName(run.ai_error) ? te(`status.${run.ai_error}`) : te('client.UNKNOWN')}</Text>
        </Alert>
      );
    case 'ready':
      return run.dropped.new_numbers > 0 ? <Text size="sm">{t('ai.dropped', { count: run.dropped.new_numbers })}</Text> : null;
  }
}

interface ListProps {
  items: readonly Suggestion[];
  run: Run;
  labels: Map<string, string>;
  revision: number;
}

function Cards({ items, run, labels, revision }: ListProps) {
  const { t } = useTranslation('cv-suggestions');
  return (
    <Stack gap="sm">
      {items.map((item) => (
        <SuggestionCard
          key={`${run.id}-${String(item.n)}`}
          item={item}
          runId={run.id}
          revision={revision}
          entry={item.item_id ? (labels.get(item.item_id) ?? t('item.gone')) : ''}
        />
      ))}
    </Stack>
  );
}

function Results({ run, revision, labels }: { run: Run; revision: number; labels: Map<string, string> }) {
  const { t } = useTranslation('cv-suggestions');
  const { dateTime } = useFormatters();
  const checks = run.items.filter((s) => s.source === 'check');
  const suggestions = run.items.filter((s) => s.source === 'ai');
  const groups = bySection(suggestions);
  return (
    <Stack gap="lg">
      <Stack gap="xs">
        <Text size="sm">
          {run.cv_revision === 0
            ? t('analysedSample', { time: dateTime(run.created_at) })
            : t('analysed', { revision: run.cv_revision, time: dateTime(run.created_at) })}
        </Text>
        {revision !== run.cv_revision ? (
          <Alert color="accent" variant="light">
            {t('outdated')}
          </Alert>
        ) : null}
        <AiStatus run={run} />
      </Stack>
      <Stack gap="sm" component="section" aria-labelledby="checks-title">
        <Title order={2} size="h3" id="checks-title">
          {t('checks.title')}
        </Title>
        {checks.length === 0 ? <Text size="sm">{t('checks.none')}</Text> : <Cards items={checks} run={run} labels={labels} revision={revision} />}
      </Stack>
      {run.ai_status === 'ready' ? (
        <Stack gap="sm" component="section" aria-labelledby="suggestions-title">
          <Title order={2} size="h3" id="suggestions-title">
            {t('suggestions.title')}
          </Title>
          {groups.length === 0 ? <Text size="sm">{t('suggestions.none')}</Text> : null}
          {groups.map(([section, items]) => (
            <Stack key={section} gap="xs" component="section" aria-labelledby={`suggestions-${section}`}>
              <Title order={3} size="h5" id={`suggestions-${section}`}>
                {t(`sections.${section}`)}
              </Title>
              <Cards items={items} run={run} labels={labels} revision={revision} />
            </Stack>
          ))}
        </Stack>
      ) : null}
    </Stack>
  );
}

/** "Improve my CV": run an analysis, then accept or dismiss what it found. */
export default function SuggestionsPage(): JSX.Element {
  const { t } = useTranslation('cv-suggestions');
  const { locale } = useFormatters();
  const latest = useLatestRun();
  const current = useCurrentCv();
  const run = useRunAnalysis();
  const labels = useMemo(() => (current.data ? itemLabels(current.data.document) : new Map<string, string>()), [current.data]);

  let body;
  if (latest.isPending || current.isPending) body = <LoadingState />;
  else if (latest.isError) body = <ErrorDisplay error={latest.error} onRetry={() => void latest.refetch()} />;
  else if (current.isError) body = <ErrorDisplay error={current.error} onRetry={() => void current.refetch()} />;
  else if (!latest.data) body = <Text size="sm">{t('empty')}</Text>;
  else body = <Results run={latest.data} revision={current.data.revision} labels={labels} />;

  return (
    <Stack gap="lg">
      <div>
        <Title order={1}>{t('title')}</Title>
        <Text mt="xs">{t('intro')}</Text>
        <Text mt="xs" size="xs" c="dimmed">
          {t('privacy')}
        </Text>
      </div>
      <Group>
        <Button
          leftSection={<IconWand size={16} aria-hidden />}
          loading={run.isPending}
          disabled={latest.data?.status === 'pending'}
          onClick={() => {
            run.mutate(locale);
          }}
        >
          {latest.data ? t('runAgain') : t('run')}
        </Button>
      </Group>
      {run.error ? <ErrorDisplay error={run.error} /> : null}
      {body}
    </Stack>
  );
}
