import { Alert, Anchor, Button, Checkbox, Group, List, Loader, Paper, Stack, Text, Title } from '@mantine/core';
import { IconForms } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { AutofillRunView, FillCounts } from '../shared/autofill';
import { ERROR_CODES, ExtensionError } from '../shared/messages';
import { statusText, useErrorText } from '../shared/ui/app';
import { fillMarks } from '../theme';
import type { Autofill } from './useAutofill';

const SWATCH_SIZE = 12;

function hostsOf(origins: string[]): string {
  return origins.map((o) => o.replace(/\/\*$/, '').replace(/^https?:\/\//, '')).join(', ');
}

/** "Filled 14 · Review 3 · Left for you 2 (sensitive) · Missing 1", as the bar on the page says it. */
function Summary({ counts }: { counts: FillCounts }) {
  const { t } = useTranslation();
  const items = [
    ['filled', t('panel.application.filled', { count: counts.filled }), { background: fillMarks.filled }],
    ['review', t('panel.application.review', { count: counts.review }), { background: fillMarks.review }],
    ['sensitive', t('panel.application.sensitive', { count: counts.sensitive }), { border: `2px dashed ${fillMarks.sensitive}` }],
    ['missing', t('panel.application.missing', { count: counts.missing }), { background: fillMarks.missing }],
  ] as const;
  return (
    <List listStyleType="none" spacing={2} size="sm" aria-label={t('panel.application.summaryLabel')} data-testid="autofill-summary" m={0} p={0}>
      {items.map(([kind, text, swatch]) => (
        <List.Item key={kind} data-testid={`autofill-${kind}`}>
          <Group gap={6} wrap="nowrap">
            <span aria-hidden="true" style={{ display: 'inline-block', width: SWATCH_SIZE, height: SWATCH_SIZE, borderRadius: 3, boxSizing: 'border-box', ...swatch }} />
            <span>{text}</span>
          </Group>
        </List.Item>
      ))}
    </List>
  );
}

function RunResult({ run, autofill, backendUrl, overwrite }: { run: AutofillRunView; autofill: Autofill; backendUrl: string; overwrite: boolean }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  /** A catalogue status name from the backend, or one of the extension's own error codes. */
  const fileReason = (code: string): string =>
    /^[A-Z][A-Z0-9_]*$/.test(code) ? statusText(t, code) : errorText(new ExtensionError(ERROR_CODES.find((c) => c === code) ?? 'internal'));
  if (run.undone) {
    return (
      <Text size="sm" data-testid="autofill-undone">
        {t('panel.application.undone')}
      </Text>
    );
  }
  const learned = run.learned;
  const dropped = learned === null ? 0 : learned.dropped_sensitive + learned.dropped_profile + learned.dropped_empty;
  const nothingSaved = learned !== null && learned.created + learned.updated + learned.unchanged + dropped === 0;
  return (
    <Stack gap="xs" data-testid="autofill-result">
      <Summary counts={run.counts} />
      {run.kept > 0 ? <Text size="xs">{t('panel.application.kept', { count: run.kept })}</Text> : null}
      {run.truncated > 0 ? <Text size="xs">{t('panel.application.truncated')}</Text> : null}
      {run.fileName !== null ? (
        <Text size="xs" data-testid="autofill-file">
          {t('panel.application.fileAttached', { name: run.fileName })}
        </Text>
      ) : null}
      {run.fileError !== null ? (
        <Alert color="red" variant="light" data-testid="autofill-file-error">
          {t('panel.application.fileFailed', { reason: fileReason(run.fileError) })}
        </Alert>
      ) : null}
      {run.aiStatus === 'not_configured' ? <Text size="xs">{t('panel.application.aiNotConfigured')}</Text> : null}
      {run.aiStatus === 'failed' ? <Text size="xs">{t('panel.application.aiFailed')}</Text> : null}
      {run.unreachable.length > 0 ? (
        <Alert color="accent" variant="light" title={t('panel.application.unreachableTitle', { origins: hostsOf(run.unreachable) })} data-testid="autofill-unreachable">
          <Stack gap={6}>
            <Text size="sm">{t('panel.application.unreachableBody')}</Text>
            <Button
              size="compact-sm"
              variant="default"
              loading={autofill.busy === 'fill'}
              onClick={() => {
                autofill.allowAndFill(run.unreachable, overwrite);
              }}
            >
              {t('panel.application.allowAndFill')}
            </Button>
          </Stack>
        </Alert>
      ) : null}
      <Group gap="xs">
        <Button size="compact-sm" onClick={autofill.next} loading={autofill.busy === 'next'}>
          {t('panel.application.next')}
        </Button>
        <Button size="compact-sm" variant="default" onClick={autofill.undo} loading={autofill.busy === 'undo'}>
          {t('panel.application.undo')}
        </Button>
        <Button size="compact-sm" variant="default" onClick={autofill.save} loading={autofill.busy === 'save'} aria-describedby="autofill-save-hint">
          {t('panel.application.save')}
        </Button>
      </Group>
      {autofill.notice === 'noneLeft' ? (
        <Text size="xs" role="status">
          {t('panel.application.noneLeft')}
        </Text>
      ) : null}
      <Text size="xs" id="autofill-save-hint">
        {t('panel.application.saveHint')}
      </Text>
      {learned !== null ? (
        <Stack gap={2} role="status" data-testid="autofill-learned">
          <Text size="sm">
            {nothingSaved
              ? t('panel.application.nothingToSave')
              : t('panel.application.saved', { created: learned.created, updated: learned.updated, unchanged: learned.unchanged })}
          </Text>
          {dropped > 0 ? <Text size="xs">{t('panel.application.savedDropped', { count: dropped })}</Text> : null}
          {!nothingSaved ? (
            <Anchor href={`${backendUrl}/answers`} target="_blank" rel="noopener noreferrer" size="sm">
              {t('panel.application.openLibrary')}
            </Anchor>
          ) : null}
        </Stack>
      ) : null}
    </Stack>
  );
}

/**
 * The Application section (A-03, D-15 to D-17): "Fill application" fills the form on the page
 * from the profile, the CV and the answer library, drafts open answers for the owner to check,
 * leaves sensitive questions alone, and never sends the form.
 */
export function ApplicationSection({ autofill }: { autofill: Autofill }) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const [overwrite, setOverwrite] = useState(false);
  const { data, busy } = autofill;
  const run = data?.run ?? null;

  let body;
  if (data === null) {
    body =
      autofill.error !== null ? (
        <Alert color="red" variant="light" role="alert">
          {errorText(autofill.error)}
        </Alert>
      ) : (
        <Loader size="sm" aria-label={t('common.loading')} />
      );
  } else if (!data.paired) {
    body = (
      <Stack gap="xs">
        <Text size="sm">{t('panel.application.notPaired')}</Text>
        <Button
          variant="default"
          size="compact-sm"
          onClick={() => {
            void chrome.runtime.openOptionsPage();
          }}
        >
          {t('panel.connection.openSettings')}
        </Button>
      </Stack>
    );
  } else {
    const listing = data.listing;
    body = (
      <Stack gap="sm">
        <Text size="sm">{t('panel.application.intro')}</Text>
        {listing !== null ? (
          <Text size="sm" fw={600} data-testid="autofill-listing">
            {listing.company !== ''
              ? t('panel.application.forListing', { title: listing.title, company: listing.company })
              : t('panel.application.forListingNoCompany', { title: listing.title })}
          </Text>
        ) : (
          <Text size="xs" data-testid="autofill-no-listing">
            {t('panel.application.noListing')}
          </Text>
        )}
        <Checkbox
          size="sm"
          label={t('panel.application.overwrite')}
          description={t('panel.application.overwriteHint')}
          checked={overwrite}
          onChange={(event) => {
            setOverwrite(event.currentTarget.checked);
          }}
        />
        <Button
          size="md"
          fullWidth
          leftSection={<IconForms aria-hidden="true" size={18} />}
          loading={busy === 'fill'}
          onClick={() => {
            autofill.fill(overwrite);
          }}
        >
          {run !== null && !run.undone ? t('panel.application.fillAgain') : t('panel.application.fill')}
        </Button>
        {busy === 'fill' ? (
          <Group gap="xs" wrap="nowrap" role="status" data-testid="autofill-progress">
            <Loader size="xs" aria-hidden="true" />
            <Text size="sm">{t('panel.application.filling')}</Text>
          </Group>
        ) : null}
        {data.blocked.length > 0 ? (
          <Alert color="accent" variant="light" title={t('panel.application.blockedTitle')} data-testid="autofill-blocked">
            <Stack gap={6}>
              <Text size="sm">{t('panel.application.blockedBody', { origins: hostsOf(data.blocked) })}</Text>
              <Button
                size="compact-sm"
                onClick={() => {
                  autofill.allowAndFill(data.blocked, overwrite);
                }}
              >
                {t('panel.application.allowAndFill')}
              </Button>
            </Stack>
          </Alert>
        ) : null}
        {autofill.notice === 'permissionDenied' ? (
          <Alert color="red" variant="light" role="alert">
            {t('panel.application.permissionDenied')}
          </Alert>
        ) : null}
        {autofill.actionError !== null ? (
          <Alert color="red" variant="light" role="alert" data-testid="autofill-error">
            {errorText(autofill.actionError)}
          </Alert>
        ) : null}
        {run !== null ? <RunResult run={run} autofill={autofill} backendUrl={data.backendUrl} overwrite={overwrite} /> : null}
        <Text size="xs">{t('panel.application.neverSubmits')}</Text>
      </Stack>
    );
  }

  return (
    <Paper component="section" withBorder p="sm" aria-labelledby="application-heading" data-section="application" aria-busy={busy !== null}>
      <Stack gap="sm">
        <Title order={2} size="h4" id="application-heading">
          {t('panel.application.heading')}
        </Title>
        {body}
      </Stack>
    </Paper>
  );
}
