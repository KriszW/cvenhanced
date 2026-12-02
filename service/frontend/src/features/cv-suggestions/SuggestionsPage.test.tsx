import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { mainCv, sampleDocument } from '@/test/cv';
import { fill } from '@/test/listings';
import { renderPage } from '@/test/render';
import { bySection, fieldLabel, placeholders, remainingPlaceholders } from './model';
import SuggestionsPage from './SuggestionsPage';

const t = i18next.t.bind(i18next);
const runId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000c1';
const job = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001';

function suggestion(n: number, overrides: Partial<Schemas['CvSuggestion']> = {}): Schemas['CvSuggestion'] {
  return {
    n,
    source: 'ai',
    item_id: job,
    section: 'work',
    field: '/highlights/0',
    kind: 'missing_metric',
    message_code: 'add_metric',
    original: 'Cut latency by 40%.',
    proposed: null,
    rationale: null,
    applicable: true,
    state: 'open',
    final_text: null,
    decided_at: null,
    ...overrides,
  };
}

function run(overrides: Partial<Schemas['CvSuggestionRun']> = {}): Schemas['CvSuggestionRun'] {
  return {
    id: runId,
    status: 'ready',
    ai_status: 'ready',
    ai_error: null,
    cv_revision: 3,
    created_at: '2026-11-28T09:15:00Z',
    completed_at: '2026-11-28T09:15:30Z',
    items: [
      suggestion(0, { source: 'check', item_id: null, section: 'basics', field: '/phone', kind: 'ats_risk', message_code: 'missing_phone', original: '' }),
      suggestion(1, { source: 'check', item_id: null, section: 'basics', field: '/location', kind: 'ats_risk', message_code: 'missing_location', original: '', applicable: false }),
      suggestion(2, { proposed: 'Cut p95 latency by [X%] for [N] services.', rationale: 'Numbers show the effect.' }),
      suggestion(3, { item_id: null, section: 'basics', field: '/summary', kind: 'vague', message_code: 'be_specific', original: 'Builds calm services.', proposed: 'Builds payment services.' }),
    ],
    dropped: { unknown_field: 0, new_numbers: 1 },
    ...overrides,
  };
}

const savedCv = () => mainCv({ revision: 3, is_sample: false, updated_at: '2026-11-28T09:00:00Z', document: sampleDocument() });

describe('Improve my CV', () => {
  it('starts with no analysis and runs one in the interface language', async () => {
    let latest: Schemas['CvSuggestionRun'] | null = null;
    const calls = stubApi({
      'GET /api/v1/cv/suggestions/latest': () => (latest ? json(latest) : apiError('CV_SUGGESTIONS_NOT_FOUND', 3014, 404)),
      'GET /api/v1/cv': () => json(savedCv()),
      'POST /api/v1/cv/suggestions': () => {
        latest = run({ status: 'pending', ai_status: 'pending', completed_at: null, items: run().items.slice(0, 2) });
        return json(latest, 202);
      },
    });
    const user = userEvent.setup();
    renderPage(<SuggestionsPage />);
    expect(await screen.findByText(t('cv-suggestions:empty'))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('cv-suggestions:run') }));
    expect(await screen.findByText(t('cv-suggestions:pending'))).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ locale: 'en' });
    const checks = screen.getByRole('region', { name: t('cv-suggestions:checks.title') });
    expect(within(checks).getByText(t('cv-suggestions:codes.missing_phone'))).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: t('cv-suggestions:suggestions.title') })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('cv-suggestions:runAgain') })).toBeDisabled();
  });

  it('groups the suggestions, keeps Accept off until the placeholders are filled, and accepts the final text', async () => {
    const calls = stubApi({
      'GET /api/v1/cv/suggestions/latest': () => json(run()),
      'GET /api/v1/cv': () => json(savedCv()),
      'POST /api/v1/cv/suggestions/:id/items/:n/accept': () => json({ revision: 4, updated_at: '2026-11-28T09:20:00Z' }),
      'POST /api/v1/cv/suggestions/:id/items/:n/dismiss': () => noContent(),
    });
    const user = userEvent.setup();
    renderPage(<SuggestionsPage />);
    const suggestions = await screen.findByRole('region', { name: t('cv-suggestions:suggestions.title') });
    expect(within(suggestions).getByRole('heading', { level: 3, name: t('cv-suggestions:sections.work') })).toBeInTheDocument();
    expect(within(suggestions).getByRole('heading', { level: 3, name: t('cv-suggestions:sections.basics') })).toBeInTheDocument();
    expect(screen.getByText(t('cv-suggestions:ai.dropped', { count: 1 }))).toBeInTheDocument();

    const metric = within(suggestions).getByRole('article', {
      name: `${t('cv-suggestions:codes.add_metric')} Senior Backend Engineer, Example Payments Ltd. · ${t('cv-suggestions:fields.highlight', { number: 1 })}`,
    });
    expect(within(metric).getByText('Cut latency by 40%.')).toBeInTheDocument();
    expect(within(metric).getByText(t('cv-suggestions:item.rationale', { text: 'Numbers show the effect.' }))).toBeInTheDocument();
    const accept = within(metric).getByRole('button', { name: t('cv-suggestions:item.accept') });
    expect(accept).toBeDisabled();
    expect(within(metric).getByText(t('cv-suggestions:item.placeholders', { placeholders: '[X%], [N]' }))).toBeInTheDocument();
    fill(within(metric).getByRole('textbox', { name: t('cv-suggestions:item.text') }), 'Cut p95 latency by 30% for 4 services.');
    await waitFor(() => {
      expect(accept).toBeEnabled();
    });
    await user.click(accept);
    await waitFor(() => {
      expect(calls.find((c) => c.path.endsWith('/accept'))?.body).toEqual({ text: 'Cut p95 latency by 30% for 4 services.', revision: 3 });
    });
    expect(calls.find((c) => c.path.endsWith('/accept'))?.path).toBe(`/api/v1/cv/suggestions/${runId}/items/2/accept`);

    const checks = screen.getByRole('region', { name: t('cv-suggestions:checks.title') });
    const location = within(checks).getByRole('article', { name: `${t('cv-suggestions:codes.missing_location')} ${t('cv-suggestions:fields.location')}` });
    expect(within(location).queryByRole('button', { name: t('cv-suggestions:item.accept') })).not.toBeInTheDocument();
    expect(within(location).getByRole('link', { name: t('cv-suggestions:item.openEditor') })).toHaveAttribute('href', '/cv');
    await user.click(within(location).getByRole('button', { name: t('cv-suggestions:item.dismiss') }));
    await waitFor(() => {
      expect(calls.some((c) => c.path === `/api/v1/cv/suggestions/${runId}/items/1/dismiss`)).toBe(true);
    });
  });

  it('says when the CV changed since, and when AI is not set up or failed', async () => {
    let latest = run({ cv_revision: 2, ai_status: 'not_configured', items: run().items.slice(0, 1) });
    stubApi({ 'GET /api/v1/cv/suggestions/latest': () => json(latest), 'GET /api/v1/cv': () => json(savedCv()) });
    const first = renderPage(<SuggestionsPage />);
    expect(await screen.findByText(t('cv-suggestions:outdated'))).toBeInTheDocument();
    expect(screen.getByText(t('cv-suggestions:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('cv-suggestions:ai.openAbout') })).toHaveAttribute('href', '/about');
    first.unmount();

    latest = run({ ai_status: 'failed', ai_error: 'AI_QUOTA_EXHAUSTED', items: [] });
    renderPage(<SuggestionsPage />);
    expect(await screen.findByText(t('errors:status.AI_QUOTA_EXHAUSTED'))).toBeInTheDocument();
    expect(screen.getByText(t('cv-suggestions:checks.none'))).toBeInTheDocument();
    expect(screen.queryByText(t('cv-suggestions:outdated'))).not.toBeInTheDocument();
  });

  it('shows what was decided', async () => {
    const decided = run({
      items: [
        suggestion(0, { state: 'accepted', final_text: 'Cut p95 latency by 30%.', decided_at: '2026-11-28T09:20:00Z', proposed: 'x [X%]' }),
        suggestion(1, { field: '/summary', state: 'dismissed', decided_at: '2026-11-28T09:21:00Z' }),
      ],
    });
    stubApi({ 'GET /api/v1/cv/suggestions/latest': () => json(decided), 'GET /api/v1/cv': () => json(savedCv()) });
    renderPage(<SuggestionsPage />);
    expect(await screen.findByText(t('cv-suggestions:item.accepted'))).toBeInTheDocument();
    expect(screen.getByText('Cut p95 latency by 30%.')).toBeInTheDocument();
    expect(screen.getByText(t('cv-suggestions:item.dismissed'))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('cv-suggestions:item.accept') })).not.toBeInTheDocument();
  });
});

describe('the suggestions model', () => {
  it('finds placeholders and those still left', () => {
    expect(placeholders('Cut by [X%] for [N] teams, [X%] faster')).toEqual(['[X%]', '[N]']);
    expect(remainingPlaceholders('Cut by [X%] for [N] teams', 'Cut by 30% for [N] teams')).toEqual(['[N]']);
    expect(remainingPlaceholders(null, '[X%]')).toEqual([]);
  });

  it('names fields and groups by section', () => {
    expect(fieldLabel('/highlights/2')).toEqual({ key: 'highlight', number: 3 });
    expect(fieldLabel('/end_date')).toEqual({ key: 'dates' });
    expect(fieldLabel('')).toBeNull();
    const groups = bySection([
      suggestion(0, { section: 'work' }),
      suggestion(1, { section: 'basics' }),
      suggestion(2, { section: 'custom:0193b3a4-6f3e-7c2a-9d1e-5b8f0c000012' }),
      suggestion(3, { section: '' }),
    ]);
    expect(groups.map(([k, items]) => `${k}:${String(items.length)}`)).toEqual(['whole:1', 'basics:1', 'work:1', 'custom:1']);
  });
});
