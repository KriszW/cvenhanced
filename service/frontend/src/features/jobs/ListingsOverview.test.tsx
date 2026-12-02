import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { apiError, json, noContent, stubApi, type StubCall } from '@/test/api';
import { fill, summary } from '@/test/listings';
import { renderPage } from '@/test/render';
import JobsPage from './JobsPage';

const t = i18next.t.bind(i18next);

function listCalls(calls: StubCall[]) {
  return calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/jobs/listings');
}

describe('the list of listings', () => {
  it('shows the active listings first, then each tab with its statuses', async () => {
    const calls = stubApi({
      'GET /api/v1/jobs/listings': ({ query }) =>
        json({
          items: query.getAll('status').includes('archived') && query.getAll('status').length === 1
            ? [summary(9, { title: 'Old one', status: 'archived' })]
            : [summary(1, { status: 'applied', applied_at: '2026-11-27T10:00:00Z', deadline: '2026-12-15', status_origin: 'extension_auto' }), summary(2, { status_origin: 'extension_manual' })],
          next_cursor: null,
        }),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs');

    const list = await screen.findByRole('list', { name: t('jobs:list.label') });
    const first = within(list).getByRole('listitem', { name: 'Listing 1' });
    expect(within(first).getByRole('link', { name: 'Listing 1' })).toHaveAttribute('href', `/jobs?listing=${summary(1).id}`);
    expect(within(first).getByText(t('jobs:status.applied'))).toBeInTheDocument();
    expect(within(first).getByText(/^Deadline Dec 15, 2026$/)).toBeInTheDocument();
    expect(within(first).getByText('Example 1 Kft. · Budapest · Hybrid')).toBeInTheDocument();
    // The extension added this application by itself (A-09); the owner's own clicks get no badge.
    expect(within(first).getByText(t('jobs:list.addedAutomatically'))).toBeInTheDocument();
    expect(within(within(list).getByRole('listitem', { name: 'Listing 2' })).queryByText(t('jobs:list.addedAutomatically'))).not.toBeInTheDocument();
    expect(listCalls(calls)[0]?.query.getAll('status')).toEqual(['saved', 'applied', 'interviewing', 'offer', 'rejected', 'withdrawn']);

    await user.click(screen.getByRole('tab', { name: t('jobs:status.archived') }));
    expect(await screen.findByText('Old one')).toBeInTheDocument();
    expect(listCalls(calls).at(-1)?.query.getAll('status')).toEqual(['archived']);

    await user.click(screen.getByRole('tab', { name: t('jobs:tabs.all') }));
    await waitFor(() => {
      expect(listCalls(calls).at(-1)?.query.getAll('status')).toEqual([]);
    });
  });

  it('searches title and company, and says when nothing matches', async () => {
    const calls = stubApi({
      'GET /api/v1/jobs/listings': ({ query }) =>
        json({ items: query.get('q') ? [] : [summary(1)], next_cursor: null }),
    });
    renderPage(<JobsPage />, '/jobs');
    await screen.findByText('Listing 1');
    fill(screen.getByRole('searchbox', { name: t('jobs:search.label') }), '  fejlesztő ');
    expect(await screen.findByText(t('jobs:list.noMatch'))).toBeInTheDocument();
    expect(listCalls(calls).at(-1)?.query.get('q')).toBe('fejlesztő');
  });

  it('invites to add the first listing when there is none', async () => {
    stubApi({ 'GET /api/v1/jobs/listings': () => json({ items: [], next_cursor: null }) });
    renderPage(<JobsPage />, '/jobs?tab=all');
    expect(await screen.findByText(t('jobs:list.empty'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('jobs:add') })).toHaveAttribute('href', '/jobs?new=1');
  });

  it('loads the next page with the cursor and keeps the first', async () => {
    const calls = stubApi({
      'GET /api/v1/jobs/listings': ({ query }) =>
        query.get('before') === 'cursor-1'
          ? json({ items: [summary(2)], next_cursor: null })
          : json({ items: [summary(1)], next_cursor: 'cursor-1' }),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs');
    await screen.findByText('Listing 1');
    await user.click(screen.getByRole('button', { name: t('actions.loadMore') }));
    expect(await screen.findByText('Listing 2')).toBeInTheDocument();
    expect(screen.getByText('Listing 1')).toBeInTheDocument();
    expect(listCalls(calls).map((c) => c.query.get('before'))).toEqual([null, 'cursor-1']);
  });
});

describe('the board', () => {
  it('has a column per active status and moves a card with the keyboard', async () => {
    let status = 'saved';
    const calls = stubApi({
      'GET /api/v1/jobs/listings': ({ query }) =>
        json({ items: query.get('status') === status ? [summary(1, { status: status as 'saved' })] : [], next_cursor: null }),
      'POST /api/v1/jobs/listings/:id/status': ({ body }) => {
        status = (body as { status: string }).status;
        return noContent();
      },
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs?view=board');

    const board = await screen.findByRole('region', { name: t('jobs:board.label') });
    for (const s of ['saved', 'applied', 'interviewing', 'offer', 'rejected', 'withdrawn'] as const) {
      expect(within(board).getByRole('heading', { level: 2, name: t(`jobs:status.${s}`) })).toBeInTheDocument();
    }
    expect(within(board).queryByRole('heading', { name: t('jobs:status.archived') })).not.toBeInTheDocument();

    const saved = within(board).getByRole('region', { name: t('jobs:status.saved') });
    const move = await within(saved).findByRole('button', { name: t('jobs:board.moveLabel', { title: 'Listing 1' }) });
    move.focus();
    await user.keyboard('{Enter}');
    const item = await screen.findByRole('menuitem', { name: t('jobs:board.moveTo', { status: t('jobs:status.interviewing') }) });
    item.focus();
    await user.keyboard('{Enter}');

    const interviewing = within(board).getByRole('region', { name: t('jobs:status.interviewing') });
    expect(await within(interviewing).findByText('Listing 1')).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'POST')).toMatchObject({
      path: `/api/v1/jobs/listings/${summary(1).id}/status`,
      body: { status: 'interviewing', restore: false },
    });
  });

  it('shows the error when a move fails', async () => {
    stubApi({
      'GET /api/v1/jobs/listings': ({ query }) =>
        json({ items: query.get('status') === 'saved' ? [summary(1)] : [], next_cursor: null }),
      'POST /api/v1/jobs/listings/:id/status': () => apiError('LISTING_ARCHIVED', 4002, 409, 'trace-move'),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs?view=board');
    await user.click(await screen.findByRole('button', { name: t('jobs:board.moveLabel', { title: 'Listing 1' }) }));
    await user.click(await screen.findByRole('menuitem', { name: t('jobs:board.moveTo', { status: t('jobs:status.offer') }) }));
    expect(await screen.findByText(t('errors:status.LISTING_ARCHIVED'))).toBeInTheDocument();
    expect(screen.getByText('trace-move')).toBeInTheDocument();
  });
});
