import { Badge, Group, Stack, Text } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { errorCodeText, outcomeColor } from './describe';
import type { Run } from './queries';

/** One run: outcome, when it started and duration, counts, and any failure code. */
export function RunSummary({ run, now, showTrigger = false }: { run: Run; now: number; showTrigger?: boolean }) {
  const { t } = useTranslation('sources');
  const f = useFormatters();
  const c = run.counts;
  const outcome = run.outcome;
  const finished = outcome !== undefined;
  const dropped = c.too_old + c.parse_failed > 0;
  const countsText = t('lastRun.counts', {
    fetched: f.number(c.fetched),
    kept: f.number(c.kept),
    new: f.number(c.new),
    updated: f.number(c.updated),
    merged: f.number(c.merged),
  });
  const droppedText = dropped
    ? t('lastRun.dropped', { tooOld: f.number(c.too_old), parseFailed: f.number(c.parse_failed) })
    : '';
  const summaryLine = [countsText, droppedText].filter(Boolean).join(' · ');

  return (
    <Stack gap={2}>
      <Group gap="xs" wrap="wrap">
        <Badge color={outcomeColor(run.outcome)} variant="light" tt="none" data-testid="run-outcome">
          {outcome === undefined ? t('outcome.running') : t(`outcome.${outcome}`)}
        </Badge>
        {showTrigger ? (
          <Badge color="gray" variant="outline" tt="none">
            {t(`trigger.${run.trigger}`)}
          </Badge>
        ) : null}
        <Text size="sm" component="span">
          <time dateTime={run.started_at} title={f.dateTime(run.started_at)}>
            {t('lastRun.started', { when: f.relative(run.started_at, now) })}
          </time>
          {run.duration_ms !== undefined ? (
            <Text size="sm" c="dimmed" component="span" ml={6}>
              {t('lastRun.duration', { duration: f.duration(run.duration_ms) })}
            </Text>
          ) : null}
        </Text>
      </Group>
      {finished ? (
        <Text size="sm" c="dimmed">
          {summaryLine}
        </Text>
      ) : null}
      {run.error_code !== undefined && run.error_code !== '' ? (
        <Text size="sm" data-testid="run-error">
          {t('lastRun.reason', { reason: errorCodeText(run.error_code, t) })}
        </Text>
      ) : null}
    </Stack>
  );
}
