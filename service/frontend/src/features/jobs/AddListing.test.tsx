import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, stubApi } from '@/test/api';
import { dropped, fill, listing, listingId } from '@/test/listings';
import { renderPage } from '@/test/render';
import { fromExtraInfoLines, fromLines, toManualListing, validateListing, emptyForm } from './form';
import { statusTime } from './format';
import JobsPage from './JobsPage';

const t = i18next.t.bind(i18next);
const text = 'Senior Go Developer\nAcme Example Kft.\nRequirements:\n5+ years of Go';

function extracted(overrides: Partial<Schemas['ExtractedListing']> = {}): Schemas['ExtractedListing'] {
  return {
    source: 'generic',
    detection: 'heuristic',
    title: 'Senior Go Developer',
    company: 'Acme Example Kft.',
    workplace_type: 'remote',
    description_text: text,
    requirements: ['5+ years of Go'],
    nice_to_have: [],
    responsibilities: [],
    benefits: [],
    extra_info: [{ label: 'Team', value: 'Platform' }],
    language: 'en',
    confidence: 0.9,
    captured_at: '2026-11-28T10:00:00Z',
    ...overrides,
  };
}

async function paste(user: ReturnType<typeof userEvent.setup>) {
  fill(await screen.findByRole('textbox', { name: t('jobs:form.description') }), text);
  await user.click(screen.getByRole('textbox', { name: t('jobs:form.description') }));
}

describe('adding a listing', () => {
  it('asks for the title, company and text, then saves by hand and opens the listing', async () => {
    const saved = listing(7, { source: 'manual', detection: 'manual' });
    const calls = stubApi({
      'POST /api/v1/jobs/listings/manual': () => json({ created: true, listing: saved }, 201),
      'GET /api/v1/jobs/listings/:id': () => json(saved),
    });
    const user = userEvent.setup();
    const { router } = renderPage(<JobsPage />, '/jobs?new=1');

    await user.click(await screen.findByRole('button', { name: t('jobs:addPage.save') }));
    expect(await screen.findAllByText(t('jobs:form.required'))).toHaveLength(3);
    expect(calls.some((c) => c.method === 'POST')).toBe(false);

    await paste(user);
    fill(screen.getByRole('textbox', { name: t('jobs:form.url') }), 'jobs.example.com/1');
    fill(screen.getByRole('textbox', { name: t('jobs:form.title') }), 'Senior Go Developer');
    fill(screen.getByRole('textbox', { name: t('jobs:form.company') }), 'Acme Example Kft.');
    await user.click(screen.getByRole('button', { name: t('jobs:addPage.save') }));
    expect(await screen.findByText(t('jobs:form.invalidUrl'))).toBeInTheDocument();
    const url = screen.getByRole('textbox', { name: t('jobs:form.url') });
    fill(url, 'https://jobs.example.com/1');
    await user.click(screen.getByRole('button', { name: t('jobs:addPage.save') }));

    expect(await screen.findByRole('heading', { level: 1, name: saved.title })).toBeInTheDocument();
    expect(router.state.location.search).toBe(`?listing=${saved.id}`);
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      title: 'Senior Go Developer',
      company: 'Acme Example Kft.',
      url: 'https://jobs.example.com/1',
      description_text: text,
      requirements: [],
      nice_to_have: [],
      responsibilities: [],
      benefits: [],
      extra_info: [],
    });
  });

  it('lets AI fill the fields from the text and says what it left out', async () => {
    const calls = stubApi({
      'POST /api/v1/jobs/extract': () => json({ listing: extracted(), dropped: dropped({ total: 1, requirements: 1 }) }),
      'POST /api/v1/jobs/listings/manual': () => json({ created: true, listing: listing(8) }, 201),
      'GET /api/v1/jobs/listings/:id': () => json(listing(8)),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs?new=1');

    await user.click(await screen.findByRole('button', { name: t('jobs:addPage.extract') }));
    expect(await screen.findByText(t('jobs:form.required'))).toBeInTheDocument();
    expect(calls).toHaveLength(0);

    await paste(user);
    await user.click(screen.getByRole('button', { name: t('jobs:addPage.extract') }));
    expect(await screen.findByText(t('jobs:addPage.extracted'))).toBeInTheDocument();
    expect(screen.getByText(t('jobs:refine.dropped', { count: 1 }))).toBeInTheDocument();
    expect(calls[0]?.body).toEqual({ page_text: text });
    expect(screen.getByRole('textbox', { name: t('jobs:form.title') })).toHaveValue('Senior Go Developer');
    expect(screen.getByRole('textbox', { name: t('jobs:form.requirements') })).toHaveValue('5+ years of Go');
    expect(screen.getByRole('textbox', { name: t('jobs:form.extraInfo') })).toHaveValue('Team: Platform');
    expect(screen.getByLabelText(t('jobs:form.workplaceType'), { selector: 'input' })).toHaveValue(t('jobs:workplace.remote'));

    await user.click(screen.getByRole('button', { name: t('jobs:addPage.save') }));
    await waitFor(() => {
      expect(calls.find((c) => c.path === '/api/v1/jobs/listings/manual')?.body).toMatchObject({
        title: 'Senior Go Developer',
        requirements: ['5+ years of Go'],
        extra_info: [{ label: 'Team', value: 'Platform' }],
        workplace_type: 'remote',
        language: 'en',
      });
    });
  });

  it('explains how to set AI up when it is not configured', async () => {
    stubApi({ 'POST /api/v1/jobs/extract': () => apiError('AI_NOT_CONFIGURED', 1101, 503) });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs?new=1');
    await paste(user);
    await user.click(screen.getByRole('button', { name: t('jobs:addPage.extract') }));
    expect(await screen.findByText(t('jobs:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('jobs:ai.openAbout') })).toHaveAttribute('href', '/about');
  });

  it('links the listing that already has the address', async () => {
    stubApi({
      'POST /api/v1/jobs/listings/manual': () =>
        json({ status_code: 4003, status_name: 'LISTING_ALREADY_SAVED', trace_id: 'trace-409', message: 'x', details: { listing_id: listingId(3) } }, 409),
    });
    const user = userEvent.setup();
    renderPage(<JobsPage />, '/jobs?new=1');
    await paste(user);
    fill(screen.getByRole('textbox', { name: t('jobs:form.title') }), 'T');
    fill(screen.getByRole('textbox', { name: t('jobs:form.company') }), 'C');
    await user.click(screen.getByRole('button', { name: t('jobs:addPage.save') }));
    expect(await screen.findByText(t('errors:status.LISTING_ALREADY_SAVED'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('jobs:addPage.openSaved') })).toHaveAttribute('href', `/jobs?listing=${listingId(3)}`);
    expect(screen.getByText('trace-409')).toBeInTheDocument();
  });
});

describe('the listing form', () => {
  it('turns lines into items and "label: value" lines into facts', () => {
    expect(fromLines(' Go \n\n  \nSQL\r')).toEqual(['Go', 'SQL']);
    expect(fromExtraInfoLines('Team: Platform\nno colon\n: empty label\nStart: 2027: January\nEmpty:')).toEqual([
      { label: 'Team', value: 'Platform' },
      { label: 'Start', value: '2027: January' },
    ]);
  });

  it('checks what the API would refuse', () => {
    const errors = validateListing(
      { ...emptyForm, url: 'ftp://x', applyUrl: 'https://user:pw@example.com', language: 'english', requirements: 'x\n'.repeat(101) },
      ['title'],
    );
    expect(errors).toEqual({
      title: { key: 'required' },
      url: { key: 'invalidUrl' },
      applyUrl: { key: 'invalidUrl' },
      language: { key: 'invalidLanguage' },
      requirements: { key: 'tooMany', max: 100 },
    });
    expect(validateListing({ ...emptyForm, description: 'd'.repeat(60_001) }, [])).toEqual({ description: { key: 'tooLong', max: 60_000 } });
  });

  it('leaves out empty optional fields when saving', () => {
    expect(toManualListing({ ...emptyForm, title: ' T ', company: 'C', description: ' D ', location: '  ', workplaceType: '' })).toEqual({
      title: 'T',
      company: 'C',
      description_text: 'D',
      requirements: [],
      nice_to_have: [],
      responsibilities: [],
      benefits: [],
      extra_info: [],
    });
  });

  it('sends a status time only for another day than today', () => {
    const now = new Date(2026, 10, 28, 9, 0);
    expect(statusTime('', now)).toBeUndefined();
    expect(statusTime('2026-11-28', now)).toBeUndefined();
    expect(statusTime('2026-11-20', now)).toBe(new Date(2026, 10, 20, 12, 0).toISOString());
  });
});
