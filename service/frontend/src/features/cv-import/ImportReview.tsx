import { Alert, Anchor, Button, Grid, Group, Loader, Paper, Radio, Stack, Tabs, Text, Title } from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { IconArrowLeft, IconCheck, IconTrash } from '@tabler/icons-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { isApiError } from '@/shared/api/errors';
import { isStatusName } from '@/shared/api/statusNames';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { CvOutline } from './CvOutline';
import { FlagList } from './FlagList';
import { flaggedItems, formatBytes } from './model';
import { useApplyImport, useDiscardImport } from './mutations';
import { useCurrentCv, useImport, type CvImport } from './queries';
import { SourceBadge, StatusBadge } from './StatusBadge';

// Tabs on a phone and the apply modes (not text).
const draftTab = 'draft';
const currentTab = 'current';
const mergeMode = 'merge';
const replaceMode = 'replace';

function BackLink() {
  const { t } = useTranslation('cv-import');
  return (
    <Anchor component={Link} to="/cv-import" size="sm">
      <Group gap={4} component="span">
        <IconArrowLeft size={14} aria-hidden />
        {t('back')}
      </Group>
    </Anchor>
  );
}

function Header({ imp }: { imp: CvImport }) {
  const { t } = useTranslation('cv-import');
  const { locale, number } = useFormatters();
  const stats = imp.text_stats;
  const fromProfile = imp.format === 'linkedin_profile';
  return (
    <Stack gap={4}>
      <BackLink />
      <Group gap="sm" align="center" wrap="wrap">
        <Title order={1}>{t('review.title')}</Title>
        <StatusBadge status={imp.status} />
        {fromProfile ? <SourceBadge /> : null}
      </Group>
      <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
        {fromProfile
          ? t('review.profileFile', { name: imp.file_name })
          : t('review.file', { name: imp.file_name, format: t(`format.${imp.format}`), size: formatBytes(imp.file_size, locale) })}
      </Text>
      {stats ? (
        <Text size="xs" c="dimmed">
          {stats.pages
            ? t('review.statsPages', { pages: number(stats.pages), words: number(stats.words) })
            : t('review.stats', { words: number(stats.words), lines: number(stats.lines) })}
        </Text>
      ) : null}
      {!imp.file_available && !fromProfile ? (
        <Text size="xs" c="dimmed">
          {t('review.fileDeleted')}
        </Text>
      ) : null}
    </Stack>
  );
}

function Review({ imp, current }: { imp: CvImport; current: Schemas['MainCv'] }) {
  const { t } = useTranslation('cv-import');
  const navigate = useNavigate();
  const wide = useMediaQuery('(min-width: 62em)');
  const apply = useApplyImport();
  const discard = useDiscardImport();
  const currentQuery = useCurrentCv();
  const importQuery = useImport(imp.id);
  const [mode, setMode] = useState<Schemas['CvImportMode']>(current.is_sample ? 'replace' : 'merge');
  const [conflict, setConflict] = useState(false);
  const draft = imp.draft;
  const duplicates = useMemo(() => new Set(imp.duplicates), [imp.duplicates]);
  const flagged = useMemo(() => (draft ? flaggedItems(draft, imp.flags) : { ids: new Set<string>(), basics: false }), [draft, imp.flags]);
  if (!draft) return null;

  const onApply = async () => {
    setConflict(false);
    try {
      const res = await apply.mutateAsync({ id: imp.id, mode, revision: current.revision });
      notify({ message: t('review.applied', { count: res.added }) });
      await navigate('/cv');
    } catch (e) {
      if (isApiError(e) && e.statusName === 'CV_REVISION_CONFLICT') {
        setConflict(true);
        await Promise.all([currentQuery.refetch(), importQuery.refetch()]);
      }
    }
  };
  const onDiscard = async () => {
    try {
      await discard.mutateAsync(imp.id);
      notify({ message: t('review.discarded') });
      await navigate('/cv-import');
    } catch {
      // shown below from discard.error
    }
  };

  const draftOutline = <CvOutline doc={draft} duplicates={mode === 'merge' ? duplicates : undefined} flagged={flagged.ids} flaggedBasics={flagged.basics} />;
  const currentOutline = <CvOutline doc={current.document} />;
  const currentTitle = current.is_sample ? t('review.currentSample') : t('review.current');

  return (
    <Stack gap="md">
      {imp.text_stats?.truncated ? (
        <Alert color="accent" variant="light">
          {t('review.truncated')}
        </Alert>
      ) : null}
      <FlagList flags={imp.flags} fromProfile={imp.format === 'linkedin_profile'} />
      {!draft.basics.name ? (
        <Alert color="accent" variant="light">
          {t('review.noName')}
        </Alert>
      ) : null}
      <Paper withBorder p="md" component="section" aria-labelledby="import-apply-title">
        <Stack gap="sm">
          <Title order={2} size="h4" id="import-apply-title">
            {t('review.modeLabel')}
          </Title>
          <Radio.Group
            value={mode}
            onChange={(v) => {
              setMode(v === 'replace' ? 'replace' : 'merge');
            }}
            aria-labelledby="import-apply-title"
          >
            <Stack gap="sm">
              <Radio value={mergeMode} label={t('review.merge')} description={t('review.mergeDescription')} />
              <Radio value={replaceMode} label={t('review.replace')} description={t('review.replaceDescription')} />
            </Stack>
          </Radio.Group>
          {mode === 'merge' && duplicates.size > 0 ? <Text size="sm">{t('review.duplicates', { count: duplicates.size })}</Text> : null}
          {conflict ? (
            <Alert color="red" variant="light">
              {t('review.conflict')}
            </Alert>
          ) : null}
          {apply.error && !conflict ? <ErrorDisplay error={apply.error} /> : null}
          {discard.error ? <ErrorDisplay error={discard.error} /> : null}
          <Group gap="sm">
            <Button leftSection={<IconCheck size={16} aria-hidden />} loading={apply.isPending} onClick={() => void onApply()}>
              {t('review.apply')}
            </Button>
            <Button
              variant="default"
              leftSection={<IconTrash size={16} aria-hidden />}
              loading={discard.isPending}
              onClick={() => void onDiscard()}
            >
              {t('review.discard')}
            </Button>
          </Group>
        </Stack>
      </Paper>
      {wide ? (
        <Grid gap="lg">
          <Grid.Col span={6}>
            <Stack gap="xs" component="section" aria-labelledby="import-draft-title">
              <Title order={2} size="h4" id="import-draft-title">
                {t('review.draft')}
              </Title>
              {draftOutline}
            </Stack>
          </Grid.Col>
          <Grid.Col span={6}>
            <Stack gap="xs" component="section" aria-labelledby="import-current-title">
              <Title order={2} size="h4" id="import-current-title">
                {currentTitle}
              </Title>
              {currentOutline}
            </Stack>
          </Grid.Col>
        </Grid>
      ) : (
        <Tabs defaultValue={draftTab} keepMounted={false}>
          <Tabs.List aria-label={t('review.tabsLabel')} grow>
            <Tabs.Tab value={draftTab}>{t('review.draft')}</Tabs.Tab>
            <Tabs.Tab value={currentTab}>{t('review.current')}</Tabs.Tab>
          </Tabs.List>
          <Tabs.Panel value={draftTab} pt="md">
            {draftOutline}
          </Tabs.Panel>
          <Tabs.Panel value={currentTab} pt="md">
            {current.is_sample ? (
              <Text size="sm" mb="xs">
                {t('review.currentSample')}
              </Text>
            ) : null}
            {currentOutline}
          </Tabs.Panel>
        </Tabs>
      )}
    </Stack>
  );
}

/** One import: reading (polled), failed, ready to review and apply, or retired. */
export function ImportReview({ id }: { id: string }) {
  const { t } = useTranslation('cv-import');
  const { t: te } = useTranslation('errors');
  const { dateTime } = useFormatters();
  const imp = useImport(id);
  const current = useCurrentCv();

  if (imp.isPending) return <LoadingState />;
  if (imp.isError) {
    return (
      <Stack gap="md">
        <BackLink />
        <ErrorDisplay error={imp.error} onRetry={() => void imp.refetch()} />
      </Stack>
    );
  }
  const data = imp.data;
  let body;
  switch (data.status) {
    case 'pending':
      body = (
        <Paper withBorder p="md" role="status" aria-live="polite">
          <Group gap="sm" wrap="nowrap" align="flex-start">
            <Loader size="sm" aria-hidden />
            <Stack gap={4}>
              <Text fw={600}>{t('pending.title')}</Text>
              <Text size="sm">{t('pending.body')}</Text>
            </Stack>
          </Group>
        </Paper>
      );
      break;
    case 'failed':
      body = (
        <Alert color="red" variant="light" title={t('failed.title')}>
          <Stack gap="xs">
            <Text size="sm">{isStatusName(data.error) ? te(`status.${data.error}`) : te('client.UNKNOWN')}</Text>
            <Anchor component={Link} to="/cv-import" size="sm">
              {t('failed.again')}
            </Anchor>
          </Stack>
        </Alert>
      );
      break;
    case 'applied':
    case 'discarded':
      body = (
        <Stack gap="md">
          <Alert color="gray" variant="light">
            <Stack gap="xs">
              <Text size="sm">
                {data.status === 'applied'
                  ? t('closed.applied', { time: data.applied_at ? dateTime(data.applied_at) : '' })
                  : t('closed.discarded', { time: data.discarded_at ? dateTime(data.discarded_at) : '' })}
              </Text>
              <Anchor component={Link} to="/cv" size="sm">
                {t('closed.openEditor')}
              </Anchor>
            </Stack>
          </Alert>
          {data.draft ? <CvOutline doc={data.draft} /> : null}
        </Stack>
      );
      break;
    case 'ready':
      if (current.isPending) body = <LoadingState />;
      else if (current.isError) body = <ErrorDisplay error={current.error} onRetry={() => void current.refetch()} />;
      else body = <Review imp={data} current={current.data} />;
      break;
  }
  return (
    <Stack gap="md">
      <Header imp={data} />
      {body}
    </Stack>
  );
}
