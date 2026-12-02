import { Alert, Anchor, Button, Grid, Group, Paper, Stack, Text, Textarea, TextInput, Title } from '@mantine/core';
import { IconArrowLeft, IconExternalLink, IconPencil, IconPuzzle, IconSparkles } from '@tabler/icons-react';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { AiError } from './AiError';
import { EditListingModal } from './EditListingModal';
import { limits } from './form';
import { hostOf, useListingDates } from './format';
import { ListingActionsSlot } from './ListingActionsSlot';
import { useRefineListing, useUpdateListing } from './mutations';
import { useListing } from './queries';
import { StatusBadge } from './StatusBadge';
import { needsCompleting } from './status';
import { StatusControl, StatusHistory } from './StatusControl';

type Listing = Schemas['Listing'];

function Section({ id, title, items }: { id: string; title: string; items: string[] }) {
  const { t } = useTranslation('jobs');
  return (
    <Paper withBorder p="md" component="section" aria-labelledby={id}>
      <Title order={2} size="h4" id={id} mb="xs">
        {title}
      </Title>
      {items.length === 0 ? (
        <Text size="sm" c="dimmed">
          {t('detail.noneFound')}
        </Text>
      ) : (
        <Stack component="ul" gap={4} m={0} pl="lg">
          {items.map((item, i) => (
            <Text component="li" size="sm" key={`${String(i)}-${item}`} style={{ overflowWrap: 'anywhere' }}>
              {item}
            </Text>
          ))}
        </Stack>
      )}
    </Paper>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <Text component="dt" size="sm" c="dimmed">
        {label}
      </Text>
      <Text component="dd" size="sm" m={0} style={{ overflowWrap: 'anywhere' }}>
        {children}
      </Text>
    </>
  );
}

const factsGrid = { display: 'grid', gridTemplateColumns: 'minmax(6rem, auto) 1fr', gap: '0.25rem 0.75rem', margin: 0 } as const;

function Details({ listing }: { listing: Listing }) {
  const { t } = useTranslation('jobs');
  const dates = useListingDates();
  const host = hostOf(listing.url);
  const applyHost = hostOf(listing.apply_url);
  const notStated = t('detail.notStated');
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-details">
      <Title order={2} size="h4" id="listing-details" mb="xs">
        {t('detail.details')}
      </Title>
      <dl style={factsGrid}>
        <Fact label={t('detail.fields.page')}>
          {listing.url && host ? (
            <Anchor href={listing.url} target="_blank" rel="noopener noreferrer" size="sm">
              <Group gap={4} component="span" wrap="nowrap">
                {t('detail.fields.openPage', { host })}
                <IconExternalLink size={14} aria-hidden />
              </Group>
            </Anchor>
          ) : (
            t('detail.fields.noPage')
          )}
        </Fact>
        {listing.apply_url && applyHost ? (
          <Fact label={t('detail.fields.apply')}>
            <Anchor href={listing.apply_url} target="_blank" rel="noopener noreferrer" size="sm">
              {t('detail.fields.openPage', { host: applyHost })}
            </Anchor>
          </Fact>
        ) : null}
        <Fact label={t('detail.fields.employmentType')}>{listing.employment_type || notStated}</Fact>
        <Fact label={t('detail.fields.workplaceType')}>
          {listing.workplace_type ? t(`workplace.${listing.workplace_type}`) : notStated}
        </Fact>
        <Fact label={t('detail.fields.salary')}>{listing.salary_text || notStated}</Fact>
        <Fact label={t('detail.fields.language')}>{listing.language ?? notStated}</Fact>
        {listing.posted_at ? <Fact label={t('detail.fields.posted')}>{dates.date(listing.posted_at)}</Fact> : null}
        <Fact label={t('detail.fields.saved')}>{dates.dateTime(listing.created_at)}</Fact>
        <Fact label={t('detail.fields.foundBy')}>{t(`detail.detection.${listing.detection}`)}</Fact>
      </dl>
    </Paper>
  );
}

function ExtraInfo({ listing }: { listing: Listing }) {
  const { t } = useTranslation('jobs');
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-extra">
      <Title order={2} size="h4" id="listing-extra" mb="xs">
        {t('detail.sections.extraInfo')}
      </Title>
      {listing.extra_info.length === 0 ? (
        <Text size="sm" c="dimmed">
          {t('detail.noneFound')}
        </Text>
      ) : (
        <dl style={factsGrid}>
          {listing.extra_info.map((item) => (
            <Fact key={item.label} label={item.label}>
              {item.value}
            </Fact>
          ))}
        </dl>
      )}
    </Paper>
  );
}

function Description({ text }: { text: string }) {
  const { t } = useTranslation('jobs');
  const [open, setOpen] = useState(false);
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-description">
      <Group justify="space-between" wrap="wrap" gap="xs">
        <Title order={2} size="h4" id="listing-description">
          {t('detail.sections.description')}
        </Title>
        {text ? (
          <Button
            variant="subtle"
            size="xs"
            aria-expanded={open}
            aria-controls="listing-description-text"
            onClick={() => {
              setOpen((o) => !o);
            }}
          >
            {open ? t('detail.hideDescription') : t('detail.showDescription')}
          </Button>
        ) : null}
      </Group>
      {text ? (
        <Text id="listing-description-text" size="sm" mt="xs" hidden={!open} style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
          {text}
        </Text>
      ) : (
        <Text size="sm" c="dimmed" mt="xs">
          {t('detail.noDescription')}
        </Text>
      )}
    </Paper>
  );
}

function DeadlineEditor({ listing }: { listing: Listing }) {
  const { t } = useTranslation('jobs');
  const update = useUpdateListing(listing.id);
  const [value, setValue] = useState(listing.deadline ?? '');
  const save = (deadline: string) => {
    update.mutate(
      { deadline },
      {
        onSuccess: () => {
          setValue(deadline);
          notify({ message: t('deadline.saved') });
        },
      },
    );
  };
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-deadline">
      <Title order={2} size="h4" id="listing-deadline" mb="xs">
        {t('deadline.title')}
      </Title>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          save(value);
        }}
        noValidate
      >
        <Stack gap="sm">
          <TextInput
            type="date"
            label={t('deadline.label')}
            value={value}
            onChange={(event) => {
              setValue(event.currentTarget.value);
            }}
          />
          {update.isError ? <ErrorDisplay error={update.error} /> : null}
          <Group gap="xs">
            <Button type="submit" size="xs" loading={update.isPending} disabled={value === (listing.deadline ?? '')}>
              {t('deadline.save')}
            </Button>
            {listing.deadline ? (
              <Button
                size="xs"
                variant="default"
                onClick={() => {
                  save('');
                }}
              >
                {t('deadline.clear')}
              </Button>
            ) : null}
          </Group>
        </Stack>
      </form>
    </Paper>
  );
}

function NotesEditor({ listing }: { listing: Listing }) {
  const { t } = useTranslation('jobs');
  const update = useUpdateListing(listing.id);
  const [notes, setNotes] = useState(listing.notes);
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-notes">
      <Title order={2} size="h4" id="listing-notes" mb="xs">
        {t('notes.title')}
      </Title>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          update.mutate(
            { notes },
            {
              onSuccess: () => {
                notify({ message: t('notes.saved') });
              },
            },
          );
        }}
        noValidate
      >
        <Stack gap="sm">
          <Textarea
            label={t('notes.label')}
            value={notes}
            onChange={(event) => {
              setNotes(event.currentTarget.value);
            }}
            autosize
            minRows={3}
            maxRows={12}
            maxLength={limits.notes}
          />
          {update.isError ? <ErrorDisplay error={update.error} /> : null}
          <Group>
            <Button type="submit" size="xs" loading={update.isPending} disabled={notes === listing.notes}>
              {t('notes.save')}
            </Button>
          </Group>
        </Stack>
      </form>
    </Paper>
  );
}

function RefineResult({ result }: { result: Schemas['ListingRefined'] }) {
  const { t } = useTranslation('jobs');
  return (
    <Alert color="brand" variant="light" icon={<IconSparkles aria-hidden />}>
      <Stack gap={4}>
        <Text size="sm">
          {result.changed_fields.length > 0 ? t('refine.changed', { count: result.changed_fields.length }) : t('refine.nothing')}
        </Text>
        {result.dropped.total > 0 ? <Text size="sm">{t('refine.dropped', { count: result.dropped.total })}</Text> : null}
      </Stack>
    </Alert>
  );
}

function ListingView({ listing }: { listing: Listing }) {
  const { t } = useTranslation('jobs');
  const refine = useRefineListing(listing.id);
  const [editing, setEditing] = useState(false);
  const title = listing.title || t('list.untitled');
  const place = [listing.company, listing.location].filter(Boolean).join(' · ');

  return (
    <Stack gap="lg">
      <Anchor component={Link} to="/jobs" size="sm">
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
          {place ? <Text style={{ overflowWrap: 'anywhere' }}>{place}</Text> : null}
          <Group gap="xs">
            <Text size="sm">{t('detail.statusLabel')}</Text>
            <StatusBadge status={listing.status} />
          </Group>
        </Stack>
        <Group gap="xs">
          <Button
            variant="default"
            leftSection={<IconPencil size={16} aria-hidden />}
            onClick={() => {
              setEditing(true);
            }}
          >
            {t('edit.button')}
          </Button>
          <Button
            variant="light"
            leftSection={<IconSparkles size={16} aria-hidden />}
            loading={refine.isPending}
            onClick={() => {
              refine.mutate();
            }}
            title={t('refine.hint')}
          >
            {t('refine.button')}
          </Button>
        </Group>
      </Group>
      {refine.isError ? <AiError error={refine.error} /> : null}
      {refine.isSuccess ? <RefineResult result={refine.data} /> : null}
      {needsCompleting(listing) ? (
        <Alert color="accent" variant="light" icon={<IconPuzzle aria-hidden />} data-testid="listing-incomplete">
          <Text size="sm">{t('detail.incomplete')}</Text>
        </Alert>
      ) : null}
      <Grid gap="md">
        <Grid.Col span={{ base: 12, md: 7 }}>
          <Stack gap="md">
            <Section id="listing-requirements" title={t('detail.sections.requirements')} items={listing.requirements} />
            <Section id="listing-nice" title={t('detail.sections.niceToHave')} items={listing.nice_to_have} />
            <Section id="listing-responsibilities" title={t('detail.sections.responsibilities')} items={listing.responsibilities} />
            <Section id="listing-benefits" title={t('detail.sections.benefits')} items={listing.benefits} />
            <ExtraInfo listing={listing} />
            <Description text={listing.description_text} />
          </Stack>
        </Grid.Col>
        <Grid.Col span={{ base: 12, md: 5 }}>
          <Stack gap="md">
            <ListingActionsSlot listingId={listing.id} listingTitle={title} />
            <StatusControl key={listing.status} listing={listing} />
            <Details listing={listing} />
            <DeadlineEditor listing={listing} />
            <NotesEditor listing={listing} />
            <StatusHistory history={listing.status_history} />
          </Stack>
        </Grid.Col>
      </Grid>
      <EditListingModal
        listing={listing}
        opened={editing}
        onClose={() => {
          setEditing(false);
        }}
      />
    </Stack>
  );
}

/** One listing: its sections, its place in the tracker, notes, deadline and history. */
export function ListingDetail({ id }: { id: string }) {
  const { t } = useTranslation('jobs');
  const listing = useListing(id);
  if (listing.isPending) return <LoadingState />;
  if (listing.isError) {
    return (
      <Stack gap="md">
        <Anchor component={Link} to="/jobs" size="sm">
          {t('detail.back')}
        </Anchor>
        <ErrorDisplay error={listing.error} onRetry={() => void listing.refetch()} />
      </Stack>
    );
  }
  return <ListingView key={listing.data.id} listing={listing.data} />;
}
