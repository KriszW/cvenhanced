import { Alert, Anchor, Badge, Button, Grid, Group, Loader, Paper, Stack, Tabs, Text, Title } from '@mantine/core';
import { IconArrowLeft, IconExternalLink, IconShieldCheck } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { AiError, StatusBadge } from './components/common';
import { useErrorCodeText, useLanguageName } from './hooks';
import { ComparePanel } from './components/ComparePanel';
import { CoverLetterPanel } from './components/CoverLetterPanel';
import { DocumentEditor } from './components/DocumentEditor';
import { Downloads } from './components/Downloads';
import { InterviewPrepPanel } from './components/InterviewPrepPanel';
import { HonestyPanel, MatchPanel } from './components/MatchPanel';
import { PreviewFrame } from './components/PreviewFrame';
import { isWorking, listingPath, type Tailoring } from './model';
import { useRetryTailoring } from './mutations';
import { useTailoring } from './queries';

const tabs = ['cv', 'match', 'compare', 'letter', 'prep'] as const;
type Tab = (typeof tabs)[number];
const [cvTab, matchTab, compareTab, letterTab, prepTab] = tabs;

function Header({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const languageName = useLanguageName();
  const title = tailoring.listing_title || t('list.untitled');
  return (
    <Stack gap="xs">
      <Anchor component={Link} to="/tailoring" size="sm">
        <Group gap={4} component="span" wrap="nowrap">
          <IconArrowLeft size={14} aria-hidden />
          {t('detail.back')}
        </Group>
      </Anchor>
      <Group justify="space-between" align="flex-start" wrap="wrap" gap="sm">
        <Stack gap={4} style={{ minWidth: 0, flex: '1 1 20rem' }}>
          <Title order={1} style={{ overflowWrap: 'anywhere' }}>
            {title}
          </Title>
          <Text style={{ overflowWrap: 'anywhere' }}>
            {t('detail.meta', {
              company: tailoring.listing_company || t('list.untitled'),
              language: languageName(tailoring.language),
              template: t(`templates.${tailoring.template_id}`),
            })}
          </Text>
          {tailoring.source_cv_revision ? (
            <Text size="sm" c="dimmed">
              {t('detail.source', { revision: tailoring.source_cv_revision })}
            </Text>
          ) : null}
          <Group gap="xs" wrap="wrap">
            <Text size="sm">{t('detail.statusLabel')}</Text>
            <StatusBadge status={tailoring.status} />
            {tailoring.page_count ? (
              <Badge variant="default" tt="none">
                {t('detail.pageCount', { count: tailoring.page_count })}
              </Badge>
            ) : null}
            {tailoring.target_pages ? (
              <Badge variant="default" tt="none">
                {t('detail.targetPages', { count: tailoring.target_pages })}
              </Badge>
            ) : null}
          </Group>
        </Stack>
        <Stack gap="xs" align="flex-end">
          {tailoring.status === 'ready' ? <Downloads id={tailoring.id} kind="cv" /> : null}
          <Anchor component={Link} to={listingPath(tailoring.listing_id)} size="sm">
            <Group gap={4} component="span" wrap="nowrap">
              {t('detail.openListing')}
              <IconExternalLink size={14} aria-hidden />
            </Group>
          </Anchor>
        </Stack>
      </Group>
    </Stack>
  );
}

function Working({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  return (
    <Paper withBorder p="md" role="status">
      <Group gap="sm" wrap="nowrap" align="flex-start">
        <Loader size="sm" aria-hidden />
        <Stack gap={4}>
          <Text>{t('detail.working', { title: tailoring.listing_title || t('list.untitled') })}</Text>
          <Text size="sm" c="dimmed">
            {t('detail.workingHint')}
          </Text>
        </Stack>
      </Group>
    </Paper>
  );
}

function Failed({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const errorText = useErrorCodeText();
  const retry = useRetryTailoring(tailoring.id);
  return (
    <Alert color="red" variant="light" title={t('detail.failed')}>
      <Stack gap="sm">
        <Text size="sm">{errorText(tailoring.error_code)}</Text>
        {retry.isError ? <AiError error={retry.error} /> : null}
        <Group>
          <Button
            size="xs"
            variant="light"
            color="red"
            loading={retry.isPending}
            onClick={() => {
              retry.mutate();
            }}
          >
            {t('detail.retry')}
          </Button>
        </Group>
      </Stack>
    </Alert>
  );
}

function HonestySummary({ tailoring, onShow }: { tailoring: Tailoring; onShow: () => void }) {
  const { t } = useTranslation('tailoring');
  const count = tailoring.honesty_report?.rejected_changes.length ?? 0;
  return (
    <Alert color={count > 0 ? 'accent' : 'brand'} variant="light" icon={<IconShieldCheck aria-hidden />}>
      <Group gap="sm" wrap="wrap">
        <Text size="sm">{count > 0 ? t('detail.honesty', { count }) : t('detail.honestyNone')}</Text>
        {count > 0 ? (
          <Button size="compact-sm" variant="subtle" onClick={onShow}>
            {t('detail.showHonesty')}
          </Button>
        ) : null}
      </Group>
    </Alert>
  );
}

function Ready({ tailoring, onReload }: { tailoring: Tailoring; onReload: () => void }) {
  const { t } = useTranslation('tailoring');
  const [tab, setTab] = useState<Tab>(cvTab);
  const doc = tailoring.document;
  const source = tailoring.source_document;
  if (!doc || !source) return null;
  const overTarget =
    tailoring.target_pages !== undefined &&
    tailoring.page_count !== undefined &&
    tailoring.page_count > tailoring.target_pages;
  return (
    <Stack gap="md">
      <HonestySummary
        tailoring={tailoring}
        onShow={() => {
          setTab(matchTab);
        }}
      />
      {overTarget ? (
        <Alert color="accent" variant="light">
          <Text size="sm">
            {t('detail.overTarget', { pages: tailoring.page_count, target: tailoring.target_pages })}
          </Text>
        </Alert>
      ) : null}
      <Tabs
        value={tab}
        onChange={(value) => {
          const next = tabs.find((v) => v === value);
          if (next) setTab(next);
        }}
        keepMounted={false}
      >
        <Tabs.List aria-label={t('detail.tabs.label')}>
          {tabs.map((value) => (
            <Tabs.Tab key={value} value={value}>
              {t(`detail.tabs.${value}`)}
            </Tabs.Tab>
          ))}
        </Tabs.List>
        <Tabs.Panel value={cvTab} pt="md">
          <Grid gap="md">
            <Grid.Col span={{ base: 12, lg: 5 }}>
              <DocumentEditor key={tailoring.revision} tailoring={tailoring} source={source} document={doc} onReload={onReload} />
            </Grid.Col>
            <Grid.Col span={{ base: 12, lg: 7 }}>
              <Paper withBorder p="md" component="section" aria-labelledby="preview-title" style={{ position: 'sticky', top: 'var(--app-shell-header-height, 0px)' }}>
                <Title order={2} size="h4" id="preview-title" mb="xs">
                  {t('preview.title')}
                </Title>
                <PreviewFrame id={tailoring.id} revision={tailoring.revision} pageSize={doc.layout.page_size} height={720} />
              </Paper>
            </Grid.Col>
          </Grid>
        </Tabs.Panel>
        <Tabs.Panel value={matchTab} pt="md">
          <Stack gap="md">
            <MatchPanel tailoring={tailoring} />
            <HonestyPanel tailoring={tailoring} />
          </Stack>
        </Tabs.Panel>
        <Tabs.Panel value={compareTab} pt="md">
          <ComparePanel source={source} doc={doc} />
        </Tabs.Panel>
        <Tabs.Panel value={letterTab} pt="md">
          <CoverLetterPanel tailoring={tailoring} />
        </Tabs.Panel>
        <Tabs.Panel value={prepTab} pt="md">
          <InterviewPrepPanel tailoring={tailoring} />
        </Tabs.Panel>
      </Tabs>
    </Stack>
  );
}

/** One tailoring: while it runs, its progress; when ready, match, honesty, editor, preview, letter, interview prep. */
export function TailoringDetail({ id }: { id: string }) {
  const { t } = useTranslation('tailoring');
  const query = useTailoring(id);
  if (query.isPending) return <LoadingState />;
  if (query.isError) {
    return (
      <Stack gap="md">
        <Anchor component={Link} to="/tailoring" size="sm">
          {t('detail.back')}
        </Anchor>
        <ErrorDisplay error={query.error} onRetry={() => void query.refetch()} />
      </Stack>
    );
  }
  const tailoring = query.data;
  return (
    <Stack gap="lg">
      <Header tailoring={tailoring} />
      {isWorking(tailoring.status) ? <Working tailoring={tailoring} /> : null}
      {tailoring.status === 'failed' ? <Failed tailoring={tailoring} /> : null}
      {tailoring.status === 'ready' ? <Ready tailoring={tailoring} onReload={() => void query.refetch()} /> : null}
    </Stack>
  );
}
