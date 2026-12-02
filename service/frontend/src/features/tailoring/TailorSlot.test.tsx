import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, stubApi } from '@/test/api';
import { listingId } from '@/test/listings';
import { renderRoutes } from '@/test/render';
import { tailoring, tailoringId, tailoringSummary } from '@/test/tailoring';
import TailorSlot from './TailorSlot';

const t = i18next.t.bind(i18next);
const listing = listingId(1);

function preview(overrides: Partial<Schemas['MatchPreview']> = {}): Schemas['MatchPreview'] {
  return {
    listing_id: listing,
    score: 67,
    keywords: ['Go', 'PostgreSQL', 'Kubernetes'],
    matched_keywords: ['Go', 'PostgreSQL'],
    missing_keywords: ['Kubernetes'],
    ...overrides,
  };
}

function renderSlot() {
  return renderRoutes(
    [
      { path: '/jobs', element: <TailorSlot listingId={listing} listingTitle="Senior Go Developer" /> },
      { path: '/tailoring', element: <p>tailoring page</p> },
    ],
    `/jobs?listing=${listing}`,
  );
}

describe('Tailor CV on a listing', () => {
  it('shows the keyword match without AI and the earlier tailorings of the listing', async () => {
    const calls = stubApi({
      'GET /api/v1/tailorings/match-preview': () => json(preview()),
      'GET /api/v1/tailorings': () => json({ items: [tailoringSummary(1)], next_cursor: null }),
    });
    renderSlot();
    const slot = screen.getByRole('region', { name: t('tailoring:slot.title') });
    expect(slot).toHaveAttribute('data-slot', 'jobs.listing.actions');
    expect(await within(slot).findByText(t('tailoring:slot.preview', { matched: 2, total: 3, score: 67 }))).toBeInTheDocument();
    expect(within(within(slot).getByRole('group', { name: t('tailoring:slot.matched') })).getByText('PostgreSQL')).toBeInTheDocument();
    expect(within(within(slot).getByRole('group', { name: t('tailoring:slot.missing') })).getByText('Kubernetes')).toBeInTheDocument();
    expect(await within(slot).findByRole('link', { name: /67% match/ })).toHaveAttribute('href', `/tailoring?id=${tailoringId(1)}`);
    expect(calls.find((c) => c.path === '/api/v1/tailorings/match-preview')?.query.get('listing_id')).toBe(listing);
    const list = calls.find((c) => c.path === '/api/v1/tailorings');
    expect(list?.query.get('listing_id')).toBe(listing);
    expect(list?.query.get('limit')).toBe('5');
  });

  it('asks for the main CV first when there is none', async () => {
    stubApi({
      'GET /api/v1/tailorings/match-preview': () => apiError('TAILORING_MAIN_CV_MISSING', 5004, 422),
      'GET /api/v1/tailorings': () => json({ items: [], next_cursor: null }),
    });
    renderSlot();
    expect(await screen.findByText(t('tailoring:slot.noMainCv'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('tailoring:slot.openCv') })).toHaveAttribute('href', '/cv');
  });

  it('starts a tailoring with the listing’s defaults and opens it', async () => {
    const calls = stubApi({
      'GET /api/v1/tailorings/match-preview': () => json(preview()),
      'GET /api/v1/tailorings': () => json({ items: [], next_cursor: null }),
      'POST /api/v1/tailorings': () => json(tailoring(7, { status: 'pending' }), 202),
    });
    const user = userEvent.setup();
    const { router } = renderSlot();
    await user.click(screen.getByRole('button', { name: t('tailoring:slot.submit') }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/tailoring');
    });
    expect(router.state.location.search).toBe(`?id=${tailoringId(7)}`);
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      listing_id: listing,
      target_pages: 2,
      include_cover_letter: false,
    });
  });

  it('sends the chosen language, template, target length and cover letter', async () => {
    const calls = stubApi({
      'GET /api/v1/tailorings/match-preview': () => json(preview()),
      'GET /api/v1/tailorings': () => json({ items: [], next_cursor: null }),
      'POST /api/v1/tailorings': () => json(tailoring(7, { status: 'pending' }), 202),
    });
    const user = userEvent.setup();
    renderSlot();
    await user.click(screen.getByLabelText(t('tailoring:slot.language'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: 'Hungarian' }));
    await user.click(screen.getByLabelText(t('tailoring:slot.template'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('tailoring:templates.compact') }));
    await user.click(screen.getByLabelText(t('tailoring:slot.targetPages'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('tailoring:slot.pageOption', { count: 1 }) }));
    await user.click(screen.getByRole('checkbox', { name: t('tailoring:slot.coverLetter') }));
    await user.click(screen.getByRole('button', { name: t('tailoring:slot.submit') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
        listing_id: listing,
        language: 'hu',
        template_id: 'compact',
        target_pages: 1,
        include_cover_letter: true,
      });
    });
  });

  it('omits target_pages when No page limit is chosen', async () => {
    const calls = stubApi({
      'GET /api/v1/tailorings/match-preview': () => json(preview()),
      'GET /api/v1/tailorings': () => json({ items: [], next_cursor: null }),
      'POST /api/v1/tailorings': () => json(tailoring(7, { status: 'pending' }), 202),
    });
    const user = userEvent.setup();
    renderSlot();
    await user.click(screen.getByLabelText(t('tailoring:slot.targetPages'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('tailoring:slot.noPageLimit') }));
    await user.click(screen.getByRole('button', { name: t('tailoring:slot.submit') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
        listing_id: listing,
        include_cover_letter: false,
      });
    });
  });

  it('explains how to set AI up when it is not configured', async () => {
    stubApi({
      'GET /api/v1/tailorings/match-preview': () => json(preview()),
      'GET /api/v1/tailorings': () => json({ items: [], next_cursor: null }),
      'POST /api/v1/tailorings': () => apiError('AI_NOT_CONFIGURED', 1101, 503),
    });
    const user = userEvent.setup();
    const { router } = renderSlot();
    await user.click(screen.getByRole('button', { name: t('tailoring:slot.submit') }));
    expect(await screen.findByText(t('tailoring:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('tailoring:ai.openAbout') })).toHaveAttribute('href', '/about');
    expect(router.state.location.pathname).toBe('/jobs');
  });
});
