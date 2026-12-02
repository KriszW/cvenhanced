import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { json, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import AlertsPage from './AlertsPage';
import type { AlertFilter, DeliveryStatus, InboxItem } from './queries';

const t = i18next.t.bind(i18next);

const filter: AlertFilter = {
  skills: [],
  min_skill_overlap: 2,
  exclusions: [],
  allowed_languages: [],
  available_skills: ['Go', 'PostgreSQL', 'Kubernetes'],
  available_languages: ['en', 'hu', 'de'],
  seniorities: [],
  work_modes: ['remote', 'hybrid', 'onsite'],
  areas: [{ label: 'Budapest', city: 'Budapest', country: 'HU', radius_km: 40 }],
  remote_countries: ['HU'],
  search_terms: [
    { term: 'golang', kind: 'skill' },
    { term: 'backend developer', kind: 'role' },
  ],
  updated_at: '2026-11-28T08:00:00Z',
  discord: { mode: 'instant', digest_time: '08:00', time_zone: 'Europe/Budapest' },
};

const status: DeliveryStatus = { webhook_configured: false, pending: 2, sent: 0, failed: 0 };

const inboxItem: InboxItem = {
  id: '019ac100-0000-7000-8000-000000000001',
  created_at: '2026-11-28T09:00:00Z',
  read: false,
  link: '/discover?listing=019ac000-0000-7000-8000-000000000001',
  listing: {
    listing_id: '019ac000-0000-7000-8000-000000000001',
    title: 'Backend Developer 1',
    company: 'Acme',
    work_mode: 'hybrid',
    cities: [{ name: 'Budapest', country: 'HU' }],
    countries: ['HU'],
    remote_scope: { kind: 'unknown', regions: [], countries: [] },
    location_unclear: false,
    area: 'Budapest',
    tech: ['Go', 'Kubernetes'],
    required_languages: ['en'],
    seniority: 'senior',
    posted_at: '2026-11-28T07:00:00Z',
    posted_at_estimated: false,
    discovered_at: '2026-11-28T08:59:00Z',
    sources: [{ key: 'arbeitnow', name: 'Arbeitnow', url: 'https://www.arbeitnow.com/jobs/1' }],
    matched_by: 'title_role',
  },
  deliveries: [{ channel: 'discord', status: 'pending', attempts: 1, last_error: 'not_configured' }],
};

describe('AlertsPage', () => {
  it('shows webhook setup hint, alert inbox, and saves filter updates', async () => {
    let read = false;
    const calls = stubApi({
      'GET /api/v1/alerts/filter': () => json(filter),
      'PUT /api/v1/alerts/filter': ({ body }) =>
        json({ ...filter, ...(body as object), updated_at: '2026-11-28T10:00:00Z' }),
      'GET /api/v1/alerts/delivery-status': () => json(status),
      'GET /api/v1/alerts/inbox': () =>
        json({ items: [{ ...inboxItem, read }], next_cursor: null, unread_count: read ? 0 : 1 }),
      'POST /api/v1/alerts/inbox/read': () => {
        read = true;
        return json({ unread_count: 0 });
      },
      'POST /api/v1/alerts/test-message': () => json({ result: 'not_configured' }),
    });

    const user = userEvent.setup();
    renderPage(<AlertsPage />);

    expect(await screen.findByTestId('webhook-state')).toHaveTextContent(t('alerts:delivery.notConfigured'));
    expect(screen.getByTestId('webhook-path')).toHaveTextContent('DISCORD_WEBHOOK_URL');
    expect(screen.getByRole('link', { name: 'Backend Developer 1' })).toHaveAttribute('href', inboxItem.link);
    expect(screen.getByTestId('unread-count')).toHaveTextContent('1 unread');
    expect(screen.getByRole('link', { name: t('alerts:filter.editKeywords') })).toHaveAttribute('href', '/search-profile');

    await user.click(screen.getByRole('button', { name: t('alerts:delivery.sendTest') }));
    expect(await screen.findByTestId('test-result')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: t('alerts:inbox.markAllRead') }));
    await waitFor(() => {
      expect(screen.queryByTestId('unread-count')).not.toBeInTheDocument();
    });

    await user.click(within(document.body).getByRole('checkbox', { name: t('alerts:filter.seniority.senior') }));
    await user.click(screen.getByRole('button', { name: t('alerts:filter.save') }));
    expect(await screen.findByTestId('filter-saved')).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'PUT')?.body).toMatchObject({ seniorities: ['senior'] });
  });
});
