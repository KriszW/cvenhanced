import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { SlotProvider } from '@/shared/registry';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { dropped, fill, listing } from '@/test/listings';
import { renderPage } from '@/test/render';
import { today } from './format';
import JobsPage from './JobsPage';

const t = i18next.t.bind(i18next);
const path = (l: Schemas['Listing']) => `/jobs?listing=${l.id}`;

/** A backend for one listing that keeps what PATCH and the status change sent. */
function stubListing(initial: Schemas['Listing'], extra: Parameters<typeof stubApi>[0] = {}) {
  let current = { ...initial };
  const calls = stubApi({
    'GET /api/v1/jobs/listings/:id': () => json(current),
    'PATCH /api/v1/jobs/listings/:id': ({ body }) => {
      current = { ...current, ...(body as object) };
      return noContent();
    },
    'POST /api/v1/jobs/listings/:id/status': ({ body }) => {
      const change = body as { status: Schemas['ListingStatus']; at?: string };
      const at = change.at ?? '2026-11-28T10:00:00Z';
      current = {
        ...current,
        status: change.status,
        status_history: [...current.status_history, { from_status: current.status, to_status: change.status, at, recorded_at: '2026-11-28T10:00:00Z' }],
      };
      return noContent();
    },
    ...extra,
  });
  return calls;
}

describe('a listing', () => {
  it('shows its sections, details, history and the tailoring slot', async () => {
    const l = listing(1, {
      apply_url: 'https://apply.example.org/4821',
      status: 'applied',
      status_history: [
        { from_status: null, to_status: 'saved', at: '2026-11-25T09:00:00Z', recorded_at: '2026-11-25T09:00:00Z' },
        { from_status: 'saved', to_status: 'applied', at: '2026-11-26T12:00:00Z', recorded_at: '2026-11-28T09:00:00Z' },
      ],
    });
    stubListing(l);
    renderPage(<JobsPage />, path(l));

    expect(await screen.findByRole('heading', { level: 1, name: 'Senior Go Developer' })).toBeInTheDocument();
    const requirements = screen.getByRole('region', { name: t('jobs:detail.sections.requirements') });
    expect(within(requirements).getByText('5+ years of Go')).toBeInTheDocument();
    expect(within(screen.getByRole('region', { name: t('jobs:detail.sections.niceToHave') })).getByText(t('jobs:detail.noneFound'))).toBeInTheDocument();
    expect(within(screen.getByRole('region', { name: t('jobs:detail.sections.extraInfo') })).getByText('Platform')).toBeInTheDocument();

    const details = screen.getByRole('region', { name: t('jobs:detail.details') });
    const page = within(details).getByRole('link', { name: t('jobs:detail.fields.openPage', { host: 'jobs.example.com' }) });
    expect(page).toHaveAttribute('href', l.url);
    expect(page).toHaveAttribute('rel', 'noopener noreferrer');
    expect(within(details).getByText(t('jobs:detail.detection.json_ld'))).toBeInTheDocument();

    const history = screen.getByRole('region', { name: t('jobs:history.title') });
    expect(within(history).getByText(t('jobs:history.moved', { from: t('jobs:status.saved'), to: t('jobs:status.applied') }))).toBeInTheDocument();
    expect(within(history).getByText(/^Recorded /)).toBeInTheDocument();

    expect(screen.getByRole('region', { name: t('jobs:slot.tailorTitle') })).toHaveAttribute('data-slot', 'jobs.listing.actions');

    const description = screen.getByRole('button', { name: t('jobs:detail.showDescription') });
    expect(description).toHaveAttribute('aria-expanded', 'false');
    await userEvent.setup().click(description);
    expect(screen.getByRole('button', { name: t('jobs:detail.hideDescription') })).toHaveAttribute('aria-expanded', 'true');
  });

  it('renders what another feature contributes to the slot, without importing it', async () => {
    const l = listing(1);
    stubListing(l);
    function TailorButton({ listingId, listingTitle }: { listingId: string; listingTitle: string }) {
      return <button type="button">{`Tailor for ${listingTitle} (${listingId})`}</button>;
    }
    renderPage(
      <SlotProvider contributions={[{}, { 'jobs.listing.actions': TailorButton }]}>
        <JobsPage />
      </SlotProvider>,
      path(l),
    );
    expect(await screen.findByRole('button', { name: `Tailor for Senior Go Developer (${l.id})` })).toBeInTheDocument();
    expect(screen.queryByText(t('jobs:slot.tailorSoon'))).not.toBeInTheDocument();
  });

  it('moves the listing with a date, and restores an archived one only explicitly', async () => {
    const calls = stubListing(listing(1));
    const user = userEvent.setup();
    renderPage(<JobsPage />, path(listing(1)));
    const status = await screen.findByRole('region', { name: t('jobs:statusChange.title') });

    await user.click(within(status).getByLabelText(t('jobs:statusChange.to'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('jobs:status.applied') }));
    const when = within(status).getByLabelText(t('jobs:statusChange.when'));
    fill(when, '2026-11-20');
    await user.click(within(status).getByRole('button', { name: t('jobs:statusChange.save') }));
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1);
    });
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      status: 'applied',
      at: new Date('2026-11-20T12:00:00').toISOString(),
      restore: false,
    });
    expect(await screen.findByText(t('jobs:statusChange.done', { status: t('jobs:status.applied') }))).toBeInTheDocument();

    // A future date is refused before anything is sent.
    const again = await screen.findByRole('region', { name: t('jobs:statusChange.title') });
    await user.click(within(again).getByLabelText(t('jobs:statusChange.to'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('jobs:status.archived') }));
    fill(within(again).getByLabelText(t('jobs:statusChange.when')), '2999-01-01');
    await user.click(within(again).getByRole('button', { name: t('jobs:statusChange.save') }));
    expect(await within(again).findByText(t('jobs:statusChange.futureDate'))).toBeInTheDocument();
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1);
  });

  it('restores an archived listing', async () => {
    const calls = stubListing(listing(1, { status: 'archived' }));
    const user = userEvent.setup();
    renderPage(<JobsPage />, path(listing(1)));
    const restore = await screen.findByRole('region', { name: t('jobs:statusChange.restoreTitle') });
    expect(within(restore).getByText(t('jobs:statusChange.archivedNote'))).toBeInTheDocument();
    await user.click(within(restore).getByLabelText(t('jobs:statusChange.to'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('jobs:status.interviewing') }));
    await user.click(within(restore).getByRole('button', { name: t('jobs:statusChange.restore') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ status: 'interviewing', restore: true });
    });
  });

  it('saves notes and the deadline, and clears the deadline', async () => {
    const calls = stubListing(listing(1));
    const user = userEvent.setup();
    renderPage(<JobsPage />, path(listing(1)));
    const notes = await screen.findByRole('region', { name: t('jobs:notes.title') });
    fill(within(notes).getByRole('textbox', { name: t('jobs:notes.label') }), 'Call Anna on Monday.');
    await user.click(within(notes).getByRole('button', { name: t('jobs:notes.save') }));
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'PATCH').map((c) => c.body)).toEqual([{ notes: 'Call Anna on Monday.' }]);
    });

    const deadline = screen.getByRole('region', { name: t('jobs:deadline.title') });
    fill(within(deadline).getByLabelText(t('jobs:deadline.label')), '2026-12-15');
    await user.click(within(deadline).getByRole('button', { name: t('jobs:deadline.save') }));
    await user.click(await within(deadline).findByRole('button', { name: t('jobs:deadline.clear') }));
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'PATCH').map((c) => c.body)).toEqual([
        { notes: 'Call Anna on Monday.' },
        { deadline: '2026-12-15' },
        { deadline: '' },
      ]);
    });
  });

  it('refines with AI and says what changed and what was dropped', async () => {
    stubListing(listing(1), {
      'POST /api/v1/jobs/listings/:id/refine': () =>
        json({ changed_fields: ['requirements', 'benefits'], dropped: dropped({ total: 2, requirements: 2 }) }),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, path(listing(1)));
    await user.click(await screen.findByRole('button', { name: t('jobs:refine.button') }));
    expect(await screen.findByText(t('jobs:refine.changed', { count: 2 }))).toBeInTheDocument();
    expect(screen.getByText(t('jobs:refine.dropped', { count: 2 }))).toBeInTheDocument();
  });

  it('explains how to set AI up when it is not configured', async () => {
    stubListing(listing(1), {
      'POST /api/v1/jobs/listings/:id/refine': () => apiError('AI_NOT_CONFIGURED', 1101, 503),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, path(listing(1)));
    await user.click(await screen.findByRole('button', { name: t('jobs:refine.button') }));
    expect(await screen.findByText(t('jobs:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.getByText(t('errors:status.AI_NOT_CONFIGURED'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('jobs:ai.openAbout') })).toHaveAttribute('href', '/about');
  });

  it('edits the fields in a dialog and sends them', async () => {
    const calls = stubListing(listing(1));
    const user = userEvent.setup();
    renderPage(<JobsPage />, path(listing(1)));
    await user.click(await screen.findByRole('button', { name: t('jobs:edit.button') }));
    const dialog = await screen.findByRole('dialog', { name: t('jobs:edit.title') });
    const title = within(dialog).getByRole('textbox', { name: t('jobs:form.title') });
    fill(title, '');
    await user.click(within(dialog).getByRole('button', { name: t('jobs:edit.save') }));
    expect(await within(dialog).findByText(t('jobs:form.required'))).toBeInTheDocument();
    fill(title, 'Lead Go Developer');
    const requirements = within(dialog).getByRole('textbox', { name: t('jobs:form.requirements') });
    fill(requirements, '5+ years of Go\n  \nPostgreSQL');
    await user.click(within(dialog).getByRole('button', { name: t('jobs:edit.save') }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    const body = calls.find((c) => c.method === 'PATCH')?.body as Schemas['UpdateListing'];
    expect(body).toMatchObject({ title: 'Lead Go Developer', requirements: ['5+ years of Go', 'PostgreSQL'], url: listing(1).url, workplace_type: 'hybrid' });
    expect(await screen.findByRole('heading', { level: 1, name: 'Lead Go Developer' })).toBeInTheDocument();
  });

  it('says so when the listing does not exist', async () => {
    stubApi({ 'GET /api/v1/jobs/listings/:id': () => apiError('LISTING_NOT_FOUND', 4001, 404) });
    renderPage(<JobsPage />, path(listing(1)));
    expect(await screen.findByText(t('errors:status.LISTING_NOT_FOUND'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('jobs:detail.back') })).toHaveAttribute('href', '/jobs');
  });

  it('says in the history which moves the browser extension made, by itself or on a click there', async () => {
    const l = listing(1, {
      status: 'saved',
      status_history: [
        { from_status: null, to_status: 'saved', at: '2026-11-25T09:00:00Z', recorded_at: '2026-11-25T09:00:00Z', origin: 'manual' },
        { from_status: 'saved', to_status: 'applied', at: '2026-11-26T12:00:00Z', recorded_at: '2026-11-26T12:00:00Z', origin: 'extension_auto' },
        { from_status: 'applied', to_status: 'saved', at: '2026-11-26T12:05:00Z', recorded_at: '2026-11-26T12:05:00Z', origin: 'extension_manual' },
        // An older backend leaves the origin out: the owner's own move.
        { from_status: 'saved', to_status: 'interviewing', at: '2026-11-27T12:00:00Z', recorded_at: '2026-11-27T12:00:00Z' },
      ],
    });
    stubListing(l);
    renderPage(<JobsPage />, path(l));
    const history = await screen.findByRole('region', { name: t('jobs:history.title') });
    expect(within(history).getAllByTestId('history-origin').map((n) => n.textContent)).toEqual([t('jobs:history.byExtensionAuto'), t('jobs:history.byExtension')]);
    expect(within(history).getByText(t('jobs:history.byExtensionAuto')).closest('.mantine-Timeline-item')).toHaveTextContent(
      t('jobs:history.moved', { from: t('jobs:status.saved'), to: t('jobs:status.applied') }),
    );
    // A listing with its text: nothing to complete.
    expect(screen.queryByTestId('listing-incomplete')).not.toBeInTheDocument();
  });

  it('asks to complete a listing the extension added from an application page alone', async () => {
    const l = listing(1, {
      company: '',
      description_text: '',
      requirements: [],
      responsibilities: [],
      benefits: [],
      extra_info: [],
      detection: 'heuristic',
      confidence: 0,
      status: 'applied',
      status_history: [
        { from_status: null, to_status: 'saved', at: '2026-11-26T12:00:00Z', recorded_at: '2026-11-26T12:00:00Z', origin: 'manual' },
        { from_status: 'saved', to_status: 'applied', at: '2026-11-26T12:00:00Z', recorded_at: '2026-11-26T12:00:01Z', origin: 'extension_auto' },
      ],
    });
    stubListing(l);
    renderPage(<JobsPage />, path(l));
    expect(await screen.findByTestId('listing-incomplete')).toHaveTextContent(t('jobs:detail.incomplete'));
  });
});

describe('today', () => {
  it('is the local calendar day', () => {
    expect(today(new Date(2026, 0, 5, 23, 30))).toBe('2026-01-05');
  });
});
