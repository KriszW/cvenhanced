import { Alert, Anchor, Badge, Button, Group, List, Loader, Paper, Spoiler, Stack, Text, Title } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BADGE_THRESHOLD, type ListingCapture } from '../shared/listing';
import { callWorker, type ListingExtraction } from '../shared/messages';
import { useErrorText } from '../shared/ui/app';
import { fadeOutMask } from '../theme';
import { ListingEditor } from './ListingEditor';
import { ActionError } from './notices';
import { TrackerRow } from './TrackerRow';
import type { useListing } from './useListing';
import type { Remote } from './useRemote';

const KNOWN_EXTRA_LABELS = [
  'validThrough',
  'identifier',
  'industry',
  'occupationalCategory',
  'educationRequirements',
  'experienceRequirements',
] as const;

const SECTIONS = [
  ['requirements', 'panel.fields.requirements'],
  ['nice_to_have', 'panel.fields.niceToHave'],
  ['responsibilities', 'panel.fields.responsibilities'],
  ['benefits', 'panel.fields.benefits'],
] as const;

/** schema.org `employmentType` values (the detectors lower-case them). */
const EMPLOYMENT_TYPES = ['full_time', 'part_time', 'contractor', 'temporary', 'intern', 'volunteer', 'per_diem', 'other'] as const;

/**
 * The description's "Show the full description" link sits a little below the clipped text, and
 * the clipped text fades out above it instead of being cut mid-line under it.
 */
const DESCRIPTION_SPACING = {
  root: { marginBottom: 'calc(2rem * var(--mantine-scale))' },
  control: { marginTop: 'calc(0.375rem * var(--mantine-scale))' },
};
const DESCRIPTION_CLIPPED = { ...DESCRIPTION_SPACING, content: { maskImage: fadeOutMask, WebkitMaskImage: fadeOutMask } };
const DESCRIPTION_OPEN = DESCRIPTION_SPACING;

/** What the Listing section shows: the listing, its edit form, or the AI's reading to check. */
export type ListingMode = { kind: 'view' } | { kind: 'edit' } | { kind: 'review'; extraction: ListingExtraction };

function ItemList({ items, emptyText, labelledBy }: { items: readonly string[]; emptyText: string; labelledBy: string }) {
  if (items.length === 0) {
    return (
      <Text size="sm" fs="italic">
        {emptyText}
      </Text>
    );
  }
  return (
    <List size="sm" spacing={2} aria-labelledby={labelledBy}>
      {items.map((item, index) => (
        <List.Item key={`${String(index)}-${item}`}>{item}</List.Item>
      ))}
    </List>
  );
}

function percentOf(language: string, value: number): string {
  return new Intl.NumberFormat(language, { style: 'percent', maximumFractionDigits: 0 }).format(value);
}

/** Title, company, place, the tracker state and its actions: what fits above the CV section. */
function ListingSummary({
  capture,
  edited,
  remote,
  extracting,
  onExtract,
}: {
  capture: ListingCapture;
  edited: boolean;
  remote: Remote;
  extracting: boolean;
  onExtract: () => void;
}) {
  const { t, i18n } = useTranslation();
  const paired = remote.data?.paired === true;
  // schema.org's employment types (lower-cased by the detectors) get their name; the page's own words stay as they are.
  const employmentTypeLabel = (value: string): string => {
    const known = EMPLOYMENT_TYPES.find((key) => key === value);
    return known === undefined ? value : t(`panel.employmentType.${known}`);
  };
  return (
    <Stack gap="sm" data-testid="listing">
      {capture.detection === 'heuristic' && capture.confidence < BADGE_THRESHOLD ? (
        <Alert color="accent" variant="light">
          {t('panel.listing.lowConfidence', { percent: percentOf(i18n.language, capture.confidence) })}
        </Alert>
      ) : null}
      <Stack gap={2}>
        <Title order={3} size="h4" data-testid="listing-title">
          {capture.title ?? t('panel.fields.notStated')}
        </Title>
        {capture.company !== undefined ? (
          <Text fw={600} data-testid="listing-company">
            {capture.company}
          </Text>
        ) : null}
        {capture.location !== undefined ? (
          <Text size="sm" data-testid="listing-location">
            {capture.location}
          </Text>
        ) : null}
      </Stack>
      <Group gap="xs">
        {capture.workplace_type !== undefined ? <Badge variant="light">{t(`panel.workplace.${capture.workplace_type}`)}</Badge> : null}
        {capture.employment_type !== undefined ? (
          <Badge variant="light" color="gray" tt="none" data-testid="listing-employment-type">
            {employmentTypeLabel(capture.employment_type)}
          </Badge>
        ) : null}
        {capture.salary_text !== undefined ? (
          <Badge variant="light" color="accent" tt="none">
            {capture.salary_text}
          </Badge>
        ) : null}
        {edited ? (
          <Badge variant="outline" color="gray" tt="none">
            {t('panel.listing.edited')}
          </Badge>
        ) : null}
      </Group>
      <TrackerRow remote={remote} />
      {paired ? (
        <Group gap="xs" wrap="nowrap">
          <Text size="xs">{t('panel.extract.prompt')}</Text>
          <Button
            size="compact-xs"
            variant="subtle"
            leftSection={<IconSparkles aria-hidden="true" size={14} />}
            loading={extracting}
            onClick={onExtract}
          >
            {t('panel.extract.button')}
          </Button>
        </Group>
      ) : null}
    </Stack>
  );
}

/** Sections, more information, the description and how it was found: below the CV section. */
export function ListingDetails({ capture }: { capture: ListingCapture }) {
  const { t, i18n } = useTranslation();
  const [descriptionOpen, setDescriptionOpen] = useState(false);
  const language = i18n.language;
  const extraLabel = (label: string): string => {
    const known = KNOWN_EXTRA_LABELS.find((key) => key === label);
    return known === undefined ? label : t(`panel.extraLabel.${known}`);
  };
  const extraValue = (label: string, value: string): string => {
    if (label !== 'validThrough') return value;
    const time = Date.parse(value);
    return Number.isNaN(time) ? value : new Intl.DateTimeFormat(language, { dateStyle: 'medium' }).format(time);
  };
  const metaPairs: [string, string][] = [
    [t('panel.fields.source'), t(`panel.source.${capture.source}`)],
    [t('panel.fields.detection'), t(`panel.detection.${capture.detection}`)],
    [t('panel.fields.confidence'), percentOf(language, capture.confidence)],
  ];
  if (capture.language !== undefined) metaPairs.push([t('panel.fields.language'), capture.language]);
  if (capture.posted_at !== undefined) {
    metaPairs.push([t('panel.fields.postedAt'), new Intl.DateTimeFormat(language, { dateStyle: 'medium' }).format(Date.parse(capture.posted_at))]);
  }

  return (
    <Paper component="section" withBorder p="sm" aria-labelledby="details-heading">
      <Stack gap="sm">
        <Title order={2} size="h4" id="details-heading">
          {t('panel.details.heading')}
        </Title>
        {SECTIONS.map(([key, label]) => (
          <Stack gap={4} key={key} data-testid={`listing-${key}`}>
            <Title order={3} size="h6" id={`listing-${key}-heading`}>
              {t(label)}
            </Title>
            <ItemList items={capture[key]} emptyText={t('panel.listing.noItems')} labelledBy={`listing-${key}-heading`} />
          </Stack>
        ))}

        {capture.extra_info.length > 0 ? (
          <Stack gap={4} data-testid="listing-extra">
            <Title order={3} size="h6">
              {t('panel.fields.extraInfo')}
            </Title>
            <Stack gap={2} component="dl" m={0}>
              {capture.extra_info.map((item, index) => (
                <Group key={`${String(index)}-${item.label}`} gap="xs" wrap="nowrap" align="flex-start">
                  <Text component="dt" size="sm" fw={600}>
                    {extraLabel(item.label)}
                  </Text>
                  <Text component="dd" size="sm" m={0}>
                    {extraValue(item.label, item.value)}
                  </Text>
                </Group>
              ))}
            </Stack>
          </Stack>
        ) : null}

        {capture.description_text !== '' ? (
          <Stack gap={4}>
            <Title order={3} size="h6">
              {t('panel.fields.description')}
            </Title>
            <Spoiler
              maxHeight={96}
              expanded={descriptionOpen}
              onExpandedChange={setDescriptionOpen}
              showLabel={t('panel.listing.showDescription')}
              hideLabel={t('panel.listing.hideDescription')}
              data-testid="listing-description"
              styles={descriptionOpen ? DESCRIPTION_OPEN : DESCRIPTION_CLIPPED}
            >
              <Text size="sm" style={{ whiteSpace: 'pre-line' }}>
                {capture.description_text}
              </Text>
            </Spoiler>
          </Stack>
        ) : null}

        <Stack gap={2} component="dl" m={0}>
          {metaPairs.map(([label, value]) => (
            <Group key={label} gap="xs" wrap="nowrap">
              <Text component="dt" size="xs" fw={600}>
                {label}
              </Text>
              <Text component="dd" size="xs" m={0}>
                {value}
              </Text>
            </Group>
          ))}
        </Stack>
        {capture.apply_url !== undefined ? (
          <Anchor href={capture.apply_url} target="_blank" rel="noopener noreferrer" size="sm">
            {t('panel.listing.openApply')}
          </Anchor>
        ) : null}
      </Stack>
    </Paper>
  );
}

function EmptyState({
  onScan,
  onExtract,
  busy,
  extracting,
  paired,
}: {
  onScan: () => void;
  onExtract: () => void;
  busy: boolean;
  extracting: boolean;
  paired: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Stack gap="sm" data-testid="listing-empty">
      <Text fw={600}>{t('panel.empty.title')}</Text>
      <Text size="sm">{t('panel.empty.body')}</Text>
      <Group gap="xs">
        <Button onClick={onScan} loading={busy} disabled={extracting}>
          {t('panel.empty.scan')}
        </Button>
        <Button
          variant="default"
          leftSection={<IconSparkles aria-hidden="true" size={16} />}
          onClick={onExtract}
          loading={extracting}
          disabled={!paired || busy}
          aria-describedby="extract-ai-hint"
        >
          {t('panel.extract.button')}
        </Button>
      </Group>
      <Text size="xs" id="extract-ai-hint">
        {paired ? t('panel.empty.extractAiHint') : t('panel.empty.extractNeedsPairing')}
      </Text>
    </Stack>
  );
}

/** The AI's reading of the page, in the edit form, to check before it replaces the listing. */
function ExtractReview({ extraction, busy, onUse, onCancel }: { extraction: ListingExtraction; busy: boolean; onUse: (capture: ListingCapture) => void; onCancel: () => void }) {
  const { t } = useTranslation();
  const dropped = extraction.dropped + extraction.droppedFields.length;
  return (
    <Stack gap="sm" data-testid="extract-review">
      <Alert color="brand" variant="light" title={t('panel.extract.reviewTitle')}>
        <Stack gap={4}>
          <Text size="sm">{t('panel.extract.reviewBody')}</Text>
          {dropped > 0 ? <Text size="sm">{t('panel.extract.dropped', { count: dropped })}</Text> : null}
        </Stack>
      </Alert>
      <ListingEditor capture={extraction.capture} busy={busy} submitLabel={t('panel.extract.use')} onCancel={onCancel} onSave={onUse} />
    </Stack>
  );
}

export function ListingSection({
  tabId,
  tabReady,
  state,
  remote,
  mode,
  onModeChange,
}: {
  tabId: number | null;
  tabReady: boolean;
  state: ReturnType<typeof useListing>;
  remote: Remote;
  mode: ListingMode;
  onModeChange: (mode: ListingMode) => void;
}) {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const { loading, listing, error, busy, scan, save } = state;
  const [extracting, setExtracting] = useState(false);
  const [extractError, setExtractError] = useState<unknown>(null);
  const capture = listing?.capture ?? null;
  const backendUrl = remote.data?.backendUrl ?? '';

  const extract = (): void => {
    if (tabId === null) return;
    setExtracting(true);
    setExtractError(null);
    callWorker('listing/extract', { tabId })
      .then((extraction) => {
        onModeChange({ kind: 'review', extraction });
      })
      .catch((failure: unknown) => {
        setExtractError(failure);
      })
      .finally(() => {
        setExtracting(false);
      });
  };
  const saveAndView = (next: ListingCapture): void => {
    void save(next).then((saved) => {
      if (saved) onModeChange({ kind: 'view' });
    });
  };

  let body;
  if (!tabReady || loading) {
    body = <Loader size="sm" aria-label={t('common.loading')} />;
  } else if (tabId === null) {
    body = <Text size="sm">{t('panel.empty.noTab')}</Text>;
  } else if (mode.kind === 'review') {
    body = (
      <ExtractReview
        extraction={mode.extraction}
        busy={busy}
        onCancel={() => {
          onModeChange({ kind: 'view' });
        }}
        onUse={saveAndView}
      />
    );
  } else if (capture === null) {
    body = (
      <EmptyState
        busy={busy}
        extracting={extracting}
        paired={remote.data?.paired === true}
        onScan={() => {
          void scan('generic');
        }}
        onExtract={extract}
      />
    );
  } else if (mode.kind === 'edit') {
    body = (
      <ListingEditor
        capture={capture}
        busy={busy}
        onCancel={() => {
          onModeChange({ kind: 'view' });
        }}
        onSave={saveAndView}
      />
    );
  } else {
    body = <ListingSummary capture={capture} edited={listing?.edited ?? false} remote={remote} extracting={extracting} onExtract={extract} />;
  }

  return (
    <Paper component="section" withBorder p="sm" aria-labelledby="listing-heading" aria-busy={busy || extracting}>
      <Stack gap="sm">
        <Group justify="space-between" wrap="nowrap">
          <Title order={2} size="h4" id="listing-heading">
            {t('panel.listing.heading')}
          </Title>
          {capture !== null && mode.kind === 'view' ? (
            <Group gap="xs" wrap="nowrap">
              <Button
                size="compact-sm"
                variant="default"
                onClick={() => {
                  onModeChange({ kind: 'edit' });
                }}
              >
                {t('panel.listing.edit')}
              </Button>
              <Button
                size="compact-sm"
                variant="default"
                loading={busy}
                onClick={() => {
                  void scan('auto');
                }}
              >
                {t('panel.listing.rescan')}
              </Button>
            </Group>
          ) : null}
        </Group>
        {error !== null ? (
          <Alert color="red" variant="light" role="alert">
            {errorText(error)}
          </Alert>
        ) : null}
        {extractError !== null && mode.kind !== 'review' ? <ActionError error={extractError} backendUrl={backendUrl} purpose="extract" /> : null}
        {body}
      </Stack>
    </Paper>
  );
}
