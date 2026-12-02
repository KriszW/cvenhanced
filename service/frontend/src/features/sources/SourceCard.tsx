import { Alert, Anchor, Badge, Button, Group, NumberInput, Paper, Stack, Switch, Text, Title, VisuallyHidden } from '@mantine/core';
import { IconExternalLink, IconHistory, IconPlayerPlay } from '@tabler/icons-react';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { everyText } from './describe';
import { healthColor, healthOf } from './health';
import { useRequestRun, useUpdateSource } from './mutations';
import type { Source } from './queries';
import { RunSummary } from './RunSummary';
import classes from './SourcesPage.module.css';

export const MAX_INTERVAL = 10_080;

interface SourceCardProps {
  source: Source;
  now: number;
  onHistory: (key: string) => void;
}

export const SourceCard = memo(function SourceCard({ source, now, onHistory }: SourceCardProps) {
  const { t } = useTranslation('sources');
  const f = useFormatters();
  const headingId = `source-${source.key}`;
  const testId = `source-card-${source.key}`;
  const run = useRequestRun(source.key);
  const health = healthOf(source);

  return (
    <Paper
      component="li"
      withBorder
      aria-labelledby={headingId}
      className={classes['card']}
      data-testid={testId}
      data-health={health}
    >
      <div className={classes['cardHead']}>
        <div className={classes['cardTitle']}>
          <Title order={2} size="h3" id={headingId}>
            <Anchor href={source.home_url} target="_blank" rel="noopener noreferrer" inherit className={classes['nameLink']}>
              {source.name}
              <IconExternalLink size={14} aria-hidden />
              <VisuallyHidden component="span">{t('newTab')}</VisuallyHidden>
            </Anchor>
          </Title>
          <Badge variant="dot" color={healthColor[health]} size="md" tt="none" data-testid="source-health">
            {t(`health.${health}`)}
          </Badge>
        </div>
        <EnabledSwitch source={source} />
      </div>

      <div className={classes['facts']}>
        <Text size="sm" fw={500}>
          {t('card.recent', { count: source.listings_last_72h })}
        </Text>
        {source.enabled ? (
          <Text size="sm" c="dimmed">
            <time dateTime={source.next_run_at} title={f.dateTime(source.next_run_at)}>
              {Date.parse(source.next_run_at) <= now
                ? t('card.nextRunDue')
                : t('card.nextRun', { when: f.relative(source.next_run_at, now) })}
            </time>
          </Text>
        ) : null}
      </div>
      {source.search !== undefined && source.search.searched < source.search.total ? (
        <Text size="sm" c="dimmed" data-testid="search-cap">
          {t(`card.search.${source.search.kind}`, { searched: source.search.searched, count: source.search.total })}
        </Text>
      ) : null}

      <div className={classes['block']}>
        <Text size="xs" fw={600} c="dimmed" tt="uppercase" className={classes['blockTitle']}>
          {t('lastRun.title')}
        </Text>
        {source.running ? (
          <Text size="sm" role="status">
            {t('lastRun.running')}
          </Text>
        ) : null}
        {source.last_run === undefined ? (
          !source.running ? <Text size="sm">{t('lastRun.none')}</Text> : null
        ) : (
          <RunSummary run={source.last_run} now={now} />
        )}
      </div>

      <div className={classes['block']}>
        <IntervalForm source={source} />
      </div>

      {source.attribution !== '' ? (
        <Text size="xs" c="dimmed" data-testid="attribution">
          <VisuallyHidden component="span">{t('card.terms')}</VisuallyHidden>
          {source.attribution}
        </Text>
      ) : null}

      <div className={classes['actions']}>
        <Group gap="sm">
          <Button
            size="sm"
            leftSection={<IconPlayerPlay size={16} aria-hidden />}
            aria-label={t('run.nowLabel', { name: source.name })}
            disabled={!source.enabled || source.run_requested || source.running}
            loading={run.isPending}
            onClick={() => {
              run.mutate();
            }}
          >
            {t('run.now')}
          </Button>
          <Button
            variant="default"
            size="sm"
            leftSection={<IconHistory size={16} aria-hidden />}
            aria-label={t('history.openLabel', { name: source.name })}
            onClick={() => {
              onHistory(source.key);
            }}
          >
            {t('history.open')}
          </Button>
        </Group>
        {!source.enabled ? (
          <Text size="sm" c="dimmed" mt="xs">
            {t('run.disabled')}
          </Text>
        ) : null}
        {source.run_requested && source.enabled ? (
          <Alert variant="light" color="blue" p="xs" mt="sm" role="status" data-testid="run-requested">
            {t('run.requested')}
          </Alert>
        ) : null}
        {run.isError ? <ErrorDisplay error={run.error} /> : null}
      </div>
    </Paper>
  );
});

function EnabledSwitch({ source }: { source: Source }) {
  const { t } = useTranslation('sources');
  const update = useUpdateSource(source.key);
  const checked =
    update.isPending && update.variables.enabled !== undefined ? update.variables.enabled : source.enabled;
  return (
    <Stack gap={4} align="flex-end">
      <Switch
        checked={checked}
        label={t('card.enabled')}
        aria-label={t('card.enabledLabel', { name: source.name })}
        labelPosition="left"
        disabled={update.isPending}
        onChange={(e) => {
          update.mutate({ enabled: e.currentTarget.checked });
        }}
      />
      {update.isError ? <ErrorDisplay error={update.error} /> : null}
    </Stack>
  );
}

function IntervalForm({ source }: { source: Source }) {
  const { t } = useTranslation('sources');
  const update = useUpdateSource(source.key);
  const [value, setValue] = useState<number | string>(source.interval_minutes);
  const [stored, setStored] = useState(source.interval_minutes);
  if (stored !== source.interval_minutes) {
    setStored(source.interval_minutes);
    setValue(source.interval_minutes);
  }
  const minutes = typeof value === 'number' ? value : Number.NaN;
  const tooShort = Number.isFinite(minutes) && minutes < source.min_interval_minutes;
  const tooLong = Number.isFinite(minutes) && minutes > MAX_INTERVAL;
  const valid = Number.isInteger(minutes) && !tooShort && !tooLong;
  const changed = valid && minutes !== source.interval_minutes;

  const problem = tooShort
    ? t('interval.tooShort', { min: source.min_interval_minutes })
    : tooLong
      ? t('interval.tooLong', { max: MAX_INTERVAL })
      : '';
  const hintId = `interval-hint-${source.key}`;

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (changed) update.mutate({ interval_minutes: minutes });
      }}
    >
      <Group gap="sm" align="flex-end" wrap="nowrap">
        <NumberInput
          label={t('interval.label')}
          value={value}
          onChange={setValue}
          min={source.min_interval_minutes}
          max={MAX_INTERVAL}
          allowDecimal={false}
          allowNegative={false}
          clampBehavior="none"
          error={problem !== ''}
          aria-describedby={hintId}
          className={classes['interval']}
        />
        <Button type="submit" variant="light" disabled={!changed} loading={update.isPending}>
          {t('interval.save')}
        </Button>
      </Group>
      <div id={hintId}>
        {problem !== '' ? (
          <Text size="xs" c="red" mt={4}>
            {problem}
          </Text>
        ) : null}
        <Text size="xs" c="dimmed" mt={4}>
          {t('interval.hint', { min: source.min_interval_minutes })}
        </Text>
      </div>
      <Text size="sm" mt={4}>
        {t('interval.current', { every: everyText(source.interval_minutes, t) })}
      </Text>
      {update.isSuccess && !changed ? (
        <Text size="sm" c="var(--cve-brand-ink)" role="status">
          {t('interval.saved')}
        </Text>
      ) : null}
      {update.isError ? <ErrorDisplay error={update.error} /> : null}
    </form>
  );
}
