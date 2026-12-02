import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { json, noContent, stubApi } from '@/test/api';
import { renderPage, renderRoutes } from '@/test/render';
import InboxPage from './InboxPage';

const t = i18next.t.bind(i18next);
const listingId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e42';

type Notification = Schemas['InboxNotification'];

function note(n: number, type: string, params: Notification['params'], read = false): Notification {
  return {
    id: `0193b3a4-6f3e-7c2a-9d1e-${String(n).padStart(12, '0')}`,
    type,
    params,
    link: `/jobs?listing=${listingId}`,
    created_at: '2026-11-28T09:15:00Z',
    read_at: read ? '2026-11-28T10:00:00Z' : null,
  };
}

const listing = { listing_id: listingId, title: 'Platform Engineer', company: 'Example Kft.' };

// One of each kind of text: every deadline wording, both follow-up forms, a listing without title
// or company, and a type this build does not know.
const everyKind: Notification[] = [
  note(1, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 0 }),
  note(2, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 1 }),
  note(3, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 3 }),
  note(4, 'jobs.reminder.follow_up', { ...listing, applied_on: '2026-11-20', days: 7 }),
  note(5, 'jobs.reminder.follow_up', { listing_id: listingId, title: '', company: '', applied_on: '2026-11-27', days: 1 }),
  note(6, 'jobs.reminder.something_new', { title: 'Ignored' }),
];

const texts = {
  en: [
    'The application deadline for Platform Engineer at Example Kft. is today.',
    'The application deadline for Platform Engineer at Example Kft. is tomorrow, Dec 15, 2026.',
    'The application deadline for Platform Engineer at Example Kft. is in 3 days, Dec 15, 2026.',
    'You applied for Platform Engineer at Example Kft. 7 days ago. Time to follow up?',
    'You applied for an untitled listing 1 day ago. Time to follow up?',
    'You have a new notification.',
  ],
  hu: [
    'Ma jár le a jelentkezési határidő: Platform Engineer (Example Kft.).',
    'Holnap, 2026. dec. 15. jár le a jelentkezési határidő: Platform Engineer (Example Kft.).',
    '3 nap múlva, 2026. dec. 15. jár le a jelentkezési határidő: Platform Engineer (Example Kft.).',
    '7 napja jelentkeztél: Platform Engineer (Example Kft.). Ideje érdeklődni.',
    '1 napja jelentkeztél: cím nélküli álláshirdetés. Ideje érdeklődni.',
    'Új értesítésed érkezett.',
  ],
};

function stubInbox(items: Notification[]) {
  let state = items.map((n) => ({ ...n }));
  const calls = stubApi({
    'GET /api/v1/inbox': ({ query }) =>
      json({ items: query.get('unread') === 'true' ? state.filter((n) => n.read_at === null) : state, next_cursor: null }),
    'GET /api/v1/inbox/unread-count': () => json({ count: state.filter((n) => n.read_at === null).length }),
    'POST /api/v1/inbox/:id/read': ({ path }) => {
      state = state.map((n) => (path.endsWith(`/${n.id}/read`) ? { ...n, read_at: '2026-11-28T11:00:00Z' } : n));
      return noContent();
    },
    'POST /api/v1/inbox/read-all': () => {
      state = state.map((n) => ({ ...n, read_at: n.read_at ?? '2026-11-28T11:00:00Z' }));
      return noContent();
    },
  });
  return calls;
}

describe('InboxPage', () => {
  for (const lng of ['en', 'hu'] as const) {
    it(`writes the text of every kind of notification (${lng})`, async () => {
      await i18next.changeLanguage(lng);
      stubInbox(everyKind);
      renderPage(<InboxPage />);
      const list = await screen.findByRole('list', { name: t('inbox:list.label') });
      const rows = within(list).getAllByRole('listitem');
      expect(rows.map((row) => row.getAttribute('aria-label'))).toEqual(texts[lng]);
      // The ones about a listing link to it.
      expect(within(rows[1]!).getByRole('link', { name: texts[lng][1] })).toHaveAttribute('href', `/jobs?listing=${listingId}`);
      expect(within(rows[0]!).getByText(t('inbox:list.unread'))).toBeInTheDocument();
    });
  }

  it('marks one read, and every one read', async () => {
    const calls = stubInbox([
      note(1, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 1 }),
      note(2, 'jobs.reminder.follow_up', { ...listing, days: 7 }),
      note(3, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-01', days: 0 }, true),
    ]);
    const user = userEvent.setup();
    renderPage(<InboxPage />);
    const first = texts.en[1]!;
    await user.click(await screen.findByRole('button', { name: t('inbox:markReadLabel', { text: first }) }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: t('inbox:markReadLabel', { text: first }) })).not.toBeInTheDocument();
    });
    expect(calls.filter((c) => c.method === 'POST').map((c) => c.path)).toEqual([`/api/v1/inbox/${note(1, '', {}).id}/read`]);

    const markAll = screen.getByRole('button', { name: t('inbox:markAllRead') });
    await waitFor(() => {
      expect(markAll).toBeEnabled();
    });
    await user.click(markAll);
    expect(await screen.findByText(t('inbox:allRead'))).toBeInTheDocument();
    await waitFor(() => {
      const list = screen.getByRole('list', { name: t('inbox:list.label') });
      expect(within(list).queryAllByText(t('inbox:list.unread'))).toHaveLength(0);
    });
    expect(markAll).toBeDisabled();
    expect(calls.filter((c) => c.method === 'POST').map((c) => c.path)).toContain('/api/v1/inbox/read-all');
  });

  it('shows only the unread ones on request', async () => {
    const calls = stubInbox([note(1, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 1 }, true)]);
    const user = userEvent.setup();
    renderPage(<InboxPage />);
    await screen.findByRole('list', { name: t('inbox:list.label') });
    await user.click(screen.getByText(t('inbox:filter.unread')));
    expect(await screen.findByText(t('inbox:list.emptyUnread'))).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/api/v1/inbox' && c.query.get('unread') === 'true')).toBe(true);
  });

  it('opens the listing a notification is about and marks it read', async () => {
    const calls = stubInbox([note(1, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 1 })]);
    const user = userEvent.setup();
    const { router } = renderRoutes(
      [
        { path: '/inbox', element: <InboxPage /> },
        { path: '/jobs', element: <p>listing page</p> },
      ],
      '/inbox',
    );
    await user.click(await screen.findByRole('link', { name: texts.en[1] }));
    expect(await screen.findByText('listing page')).toBeInTheDocument();
    expect(router.state.location.search).toBe(`?listing=${listingId}`);
    await waitFor(() => {
      expect(calls.some((c) => c.method === 'POST' && c.path.endsWith('/read'))).toBe(true);
    });
  });

  it('loads the next page with the cursor and keeps the first', async () => {
    const calls = stubApi({
      'GET /api/v1/inbox': ({ query }) =>
        query.get('before') === 'cursor-1'
          ? json({ items: [note(2, 'jobs.reminder.follow_up', { ...listing, days: 7 }, true)], next_cursor: null })
          : json({ items: [note(1, 'jobs.reminder.deadline', { ...listing, deadline: '2026-12-15', days: 0 }, true)], next_cursor: 'cursor-1' }),
      'GET /api/v1/inbox/unread-count': () => json({ count: 0 }),
    });
    const user = userEvent.setup();
    renderPage(<InboxPage />);
    await screen.findByRole('link', { name: texts.en[0] });
    await user.click(screen.getByRole('button', { name: t('actions.loadMore') }));
    expect(await screen.findByRole('link', { name: texts.en[3] })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: texts.en[0] })).toBeInTheDocument();
    expect(calls.filter((c) => c.path === '/api/v1/inbox').map((c) => c.query.get('before'))).toEqual([null, 'cursor-1']);
  });

  it('says when the inbox is empty', async () => {
    stubInbox([]);
    renderPage(<InboxPage />);
    expect(await screen.findByText(t('inbox:list.empty'))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('inbox:markAllRead') })).toBeDisabled();
  });
});
