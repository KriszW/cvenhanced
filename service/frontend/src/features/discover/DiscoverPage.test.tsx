import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { renderRoutes } from '@/test/render';
import DiscoverPage from './DiscoverPage';
import type { Listing, ListingDetail, Source } from './queries';

const t = i18next.t.bind(i18next);
const HOUR = 3_600_000;
const ago = (hours: number) => new Date(Date.now() - hours * HOUR).toISOString();

function makeListing(over: Partial<Listing> = {}): Listing {
  return {
    id: '019ac000-0000-7000-8000-000000000001',
    title: 'Senior Go Engineer',
    company: 'Acme GmbH',
    work_mode: 'remote',
    location: 'Europe',
    cities: [],
    countries: [],
    remote_scope: { kind: 'regions', regions: ['EUROPE'], countries: ['HU'], text: 'Europe' },
    tech: ['Go', 'PostgreSQL', 'Kubernetes', 'Docker', 'AWS'],
    required_languages: ['en'],
    seniority: 'senior',
    employment_type: 'full_time',
    salary: { min: 6_000_000, max: 8_000_000, currency: 'EUR', period: 'year' },
    salary_text: '€60k–80k',
    posted_at: ago(2),
    posted_at_estimated: false,
    discovered_at: ago(1),
    sources: [{ key: 'remoteok', name: 'Remote OK', url: 'https://remoteok.com/remote-jobs/1' }],
    state: 'none',
    seen: false,
    ...over,
  };
}

const sourceList: Source[] = [
  {
    key: 'remoteok',
    name: 'Remote OK',
    home_url: 'https://remoteok.com',
    enabled: true,
    interval_minutes: 30,
    default_interval_minutes: 30,
    min_interval_minutes: 30,
    next_run_at: ago(-1),
    run_requested: false,
    running: false,
    listings_last_72h: 3,
    attribution: 'Jobs from Remote OK.',
  },
];

function renderDiscover(initialUrl = '/discover') {
  return renderRoutes(
    [
      { path: '/discover', element: <DiscoverPage /> },
      { path: '/jobs', element: <div>Jobs Target</div> },
    ],
    initialUrl,
  );
}

describe('DiscoverPage', () => {
  it('renders listings, opens detail drawer, marks seen, and tracks/tailors into Jobs', async () => {
    const first = makeListing();
    const detail: ListingDetail = { ...first, description: 'Go services on Kubernetes.' };
    const jobsId = '019ac999-0000-7000-8000-000000000099';
    const seenBodies: unknown[] = [];

    stubApi({
      'GET /api/v1/sources': () => json({ items: sourceList }),
      'GET /api/v1/discover/listings/tech-facets': () => json({ items: [{ name: 'Go', count: 1 }] }),
      'GET /api/v1/discover/listings': () => json({ items: [first], next_cursor: null }),
      'GET /api/v1/discover/listings/:id': () => json(detail),
      'POST /api/v1/discover/listings/seen': ({ body }) => {
        seenBodies.push(body);
        return noContent();
      },
      'POST /api/v1/discover/listings/:id/track': () =>
        json({ created: true, jobs_listing_id: jobsId, status: 'saved' }, 201),
    });

    const user = userEvent.setup();
    const { router } = renderDiscover();

    expect(await screen.findByText('Senior Go Engineer')).toBeInTheDocument();
    expect(screen.getByTestId('new-marker')).toHaveTextContent(t('discover:row.new'));

    await user.click(screen.getByRole('link', { name: 'Senior Go Engineer' }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByTestId('description')).toHaveTextContent('Go services on Kubernetes.');
    expect(within(dialog).getByTestId('attribution-remoteok')).toHaveTextContent('Jobs from Remote OK.');
    await waitFor(() => {
      expect(seenBodies).toEqual([{ ids: [first.id] }]);
    });

    await user.click(within(dialog).getByTestId('track-listing-drawer'));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/jobs');
      expect(router.state.location.search).toBe(`?listing=${jobsId}`);
      expect(router.state.location.hash).toBe('#tailor-cv');
    });
  });

  it('updates listing state from a row and sends track from a row', async () => {
    const first = makeListing();
    const jobsId = '019ac999-0000-7000-8000-000000000088';
    const calls = stubApi({
      'GET /api/v1/sources': () => json({ items: sourceList }),
      'GET /api/v1/discover/listings/tech-facets': () => json({ items: [] }),
      'GET /api/v1/discover/listings': () => json({ items: [first], next_cursor: null }),
      'PUT /api/v1/discover/listings/:id/state': ({ body }) =>
        json({ ...(body as object), state_set_at: ago(0) }),
      'POST /api/v1/discover/listings/:id/track': () =>
        json({ created: false, jobs_listing_id: jobsId, status: 'saved' }, 200),
    });

    const user = userEvent.setup();
    const { router } = renderDiscover();

    await screen.findByText('Senior Go Engineer');
    await user.click(screen.getByRole('button', { name: t('discover:action.save') }));
    expect(await screen.findByTestId('state-badge')).toHaveTextContent(t('discover:state.saved'));
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ state: 'saved' });

    await user.click(screen.getByTestId('track-listing-row'));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/jobs');
      expect(router.state.location.search).toBe(`?listing=${jobsId}`);
    });
  });

  it('shows catalogue error when tracking fails', async () => {
    const first = makeListing();
    vi.restoreAllMocks();
    stubApi({
      'GET /api/v1/sources': () => json({ items: sourceList }),
      'GET /api/v1/discover/listings/tech-facets': () => json({ items: [] }),
      'GET /api/v1/discover/listings': () => json({ items: [first], next_cursor: null }),
      'POST /api/v1/discover/listings/:id/track': () =>
        apiError('DISCOVER_LISTING_NOT_FOUND', 8001, 404, 'trace-disc-1'),
    });

    const user = userEvent.setup();
    renderDiscover();

    await screen.findByText('Senior Go Engineer');
    await user.click(screen.getByTestId('track-listing-row'));
    expect(await screen.findByText(t('errors:status.DISCOVER_LISTING_NOT_FOUND'))).toBeInTheDocument();
  });
});
