import { Button, Group, Select, Stack, Textarea, TextInput } from '@mantine/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { WORKPLACE_TYPES, type ExtraInfo, type ListingCapture, type WorkplaceType } from '../shared/listing';

type ListKey = 'requirements' | 'nice_to_have' | 'responsibilities' | 'benefits';

const LISTS: readonly (readonly [ListKey, 'requirements' | 'niceToHave' | 'responsibilities' | 'benefits'])[] = [
  ['requirements', 'requirements'],
  ['nice_to_have', 'niceToHave'],
  ['responsibilities', 'responsibilities'],
  ['benefits', 'benefits'],
];

const lines = (text: string): string[] =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');

export function parseExtraLines(text: string): ExtraInfo[] {
  const out: ExtraInfo[] = [];
  for (const line of lines(text)) {
    const index = line.indexOf(':');
    if (index <= 0) continue;
    const label = line.slice(0, index).trim();
    const value = line.slice(index + 1).trim();
    if (label !== '' && value !== '') out.push({ label, value });
  }
  return out;
}

interface Draft {
  title: string;
  company: string;
  location: string;
  employment_type: string;
  salary_text: string;
  workplace_type: WorkplaceType | '';
  lists: Record<ListKey, string>;
  extra: string;
}

function toDraft(capture: ListingCapture): Draft {
  return {
    title: capture.title ?? '',
    company: capture.company ?? '',
    location: capture.location ?? '',
    employment_type: capture.employment_type ?? '',
    salary_text: capture.salary_text ?? '',
    workplace_type: capture.workplace_type ?? '',
    lists: {
      requirements: capture.requirements.join('\n'),
      nice_to_have: capture.nice_to_have.join('\n'),
      responsibilities: capture.responsibilities.join('\n'),
      benefits: capture.benefits.join('\n'),
    },
    extra: capture.extra_info.map((e) => `${e.label}: ${e.value}`).join('\n'),
  };
}

/** The capture with the user's corrections; empty text fields are dropped. */
export function applyDraft(capture: ListingCapture, draft: Draft): ListingCapture {
  const next: ListingCapture = {
    url: capture.url,
    source: capture.source,
    detection: capture.detection,
    description_text: capture.description_text,
    requirements: lines(draft.lists.requirements),
    nice_to_have: lines(draft.lists.nice_to_have),
    responsibilities: lines(draft.lists.responsibilities),
    benefits: lines(draft.lists.benefits),
    extra_info: parseExtraLines(draft.extra),
    confidence: capture.confidence,
    captured_at: capture.captured_at,
  };
  for (const key of ['canonical_url', 'language', 'posted_at', 'apply_url'] as const) {
    const value = capture[key];
    if (value !== undefined) next[key] = value;
  }
  for (const key of ['title', 'company', 'location', 'employment_type', 'salary_text'] as const) {
    const value = draft[key].trim();
    if (value !== '') next[key] = value;
  }
  if (draft.workplace_type !== '') next.workplace_type = draft.workplace_type;
  return next;
}

export function ListingEditor({
  capture,
  busy,
  onSave,
  onCancel,
  submitLabel,
}: {
  capture: ListingCapture;
  busy: boolean;
  onSave: (capture: ListingCapture) => void;
  onCancel: () => void;
  /** The submit button's text (default "Save changes"). */
  submitLabel?: string;
}) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState<Draft>(() => toDraft(capture));
  const set = <K extends keyof Draft>(key: K, value: Draft[K]): void => {
    setDraft((d) => ({ ...d, [key]: value }));
  };

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        onSave(applyDraft(capture, draft));
      }}
    >
      <Stack gap="xs" data-testid="listing-editor">
        <TextInput label={t('panel.fields.title')} value={draft.title} onChange={(e) => { set('title', e.currentTarget.value); }} />
        <TextInput label={t('panel.fields.company')} value={draft.company} onChange={(e) => { set('company', e.currentTarget.value); }} />
        <TextInput label={t('panel.fields.location')} value={draft.location} onChange={(e) => { set('location', e.currentTarget.value); }} />
        <TextInput
          label={t('panel.fields.employmentType')}
          value={draft.employment_type}
          onChange={(e) => {
            set('employment_type', e.currentTarget.value);
          }}
        />
        <Select
          label={t('panel.fields.workplaceType')}
          clearable
          placeholder={t('panel.fields.notStated')}
          data={WORKPLACE_TYPES.map((value) => ({ value, label: t(`panel.workplace.${value}`) }))}
          value={draft.workplace_type === '' ? null : draft.workplace_type}
          onChange={(value) => {
            set('workplace_type', value ?? '');
          }}
        />
        <TextInput
          label={t('panel.fields.salary')}
          value={draft.salary_text}
          onChange={(e) => {
            set('salary_text', e.currentTarget.value);
          }}
        />
        {LISTS.map(([key, label]) => (
          <Textarea
            key={key}
            label={t(`panel.fields.${label}`)}
            description={t('panel.listing.listHint')}
            autosize
            minRows={2}
            maxRows={10}
            value={draft.lists[key]}
            onChange={(e) => {
              const value = e.currentTarget.value;
              setDraft((d) => ({ ...d, lists: { ...d.lists, [key]: value } }));
            }}
          />
        ))}
        <Textarea
          label={t('panel.fields.extraInfo')}
          description={t('panel.listing.extraHint')}
          autosize
          minRows={2}
          maxRows={8}
          value={draft.extra}
          onChange={(e) => {
            set('extra', e.currentTarget.value);
          }}
        />
        <Group gap="xs" justify="flex-end">
          <Button variant="default" onClick={onCancel} disabled={busy}>
            {t('panel.listing.cancel')}
          </Button>
          <Button type="submit" loading={busy}>
            {submitLabel ?? t('panel.listing.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}
