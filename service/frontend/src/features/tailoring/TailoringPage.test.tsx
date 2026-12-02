import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, stubApi, type StubCall } from '@/test/api';
import { fill } from '@/test/listings';
import { renderPage } from '@/test/render';
import { coverLetter, tailoring, tailoringId, tailoringSummary } from '@/test/tailoring';
import { pollMs } from './queries';
import TailoringPage from './TailoringPage';

const t = i18next.t.bind(i18next);
const id = tailoringId(1);
const detailPath = `/tailoring?id=${id}`;

function html(body: string): Response {
  return new Response(`<!doctype html><html><body>${body}</body></html>`, { headers: { 'Content-Type': 'text/html' } });
}

/** A backend for one tailoring that answers with `next()` each time it is asked. */
function stubTailoring(next: () => Schemas['Tailoring'], extra: Parameters<typeof stubApi>[0] = {}): StubCall[] {
  return stubApi({
    ...extra,
    'GET /api/v1/tailorings/:id/preview': () => html('<h1>Jordan Sample</h1>'),
    'GET /api/v1/tailorings/:id': () => json(next()),
  });
}

async function tick(ms = pollMs + 50) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

describe('the list of tailorings', () => {
  it('lists them, newest first, with score, reverted changes and status', async () => {
    stubApi({
      'GET /api/v1/tailorings': () =>
        json({
          items: [tailoringSummary(2), tailoringSummary(1, { status: 'failed', score: undefined, reverted_changes: 0 })],
          next_cursor: null,
        }),
    });
    renderPage(<TailoringPage />, '/tailoring');
    expect(await screen.findByRole('heading', { level: 1, name: t('tailoring:title') })).toBeInTheDocument();
    const list = await screen.findByRole('list', { name: t('tailoring:list.label') });
    const rows = within(list).getAllByRole('listitem');
    expect(rows).toHaveLength(2);
    const [first, second] = rows;
    if (!first || !second) throw new Error('two rows expected');
    expect(within(first).getByRole('link', { name: 'Listing 2' })).toHaveAttribute('href', `/tailoring?id=${tailoringId(2)}`);
    expect(within(first).getByText(t('tailoring:list.score', { score: 67 }))).toBeInTheDocument();
    expect(within(first).getByText(t('tailoring:list.reverted', { count: 2 }))).toBeInTheDocument();
    expect(within(second).getByText(t('tailoring:status.failed'))).toBeInTheDocument();
    expect(within(second).queryByText(t('tailoring:list.reverted', { count: 0 }))).not.toBeInTheDocument();
  });

  it('sends the owner to the job listings when there is none', async () => {
    stubApi({ 'GET /api/v1/tailorings': () => json({ items: [], next_cursor: null }) });
    renderPage(<TailoringPage />, '/tailoring');
    expect(await screen.findByText(t('tailoring:list.empty'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('tailoring:list.openJobs') })).toHaveAttribute('href', '/jobs');
  });

  it('loads the next page with the cursor', async () => {
    const calls = stubApi({
      'GET /api/v1/tailorings': ({ query }) =>
        query.get('before')
          ? json({ items: [tailoringSummary(1)], next_cursor: null })
          : json({ items: [tailoringSummary(2)], next_cursor: 'cursor-2' }),
    });
    const user = userEvent.setup();
    renderPage(<TailoringPage />, '/tailoring');
    await user.click(await screen.findByRole('button', { name: t('actions.loadMore') }));
    expect(await screen.findByRole('link', { name: 'Listing 1' })).toBeInTheDocument();
    expect(calls.map((c) => c.query.get('before'))).toEqual([null, 'cursor-2']);
    expect(screen.queryByRole('button', { name: t('actions.loadMore') })).not.toBeInTheDocument();
  });
});

describe('one tailoring', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('follows a running tailoring until it is ready, then says what the honesty check reverted', async () => {
    let asked = 0;
    stubTailoring(() => {
      asked += 1;
      return asked === 1
        ? tailoring(1, { status: 'running', document: undefined, match: undefined, honesty_report: undefined })
        : tailoring(1);
    });
    renderPage(<TailoringPage />, detailPath);
    expect(await screen.findByRole('heading', { level: 1, name: 'Senior Go Developer' })).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent(t('tailoring:detail.working', { title: 'Senior Go Developer' }));
    expect(screen.queryByRole('button', { name: t('tailoring:downloads.pdf') })).not.toBeInTheDocument();

    await tick();
    expect(await screen.findByText(t('tailoring:detail.honesty', { count: 2 }))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('tailoring:downloads.pdf') })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('tailoring:detail.openListing') })).toHaveAttribute(
      'href',
      '/jobs?listing=0193b3a4-6f3e-7c2a-9d1e-000000000001',
    );
    expect(await screen.findByTitle(t('tailoring:preview.frameTitle'))).toHaveAttribute('sandbox', '');

    // Ready, it is not asked for again.
    const before = asked;
    await tick(pollMs * 3);
    expect(asked).toBe(before);

    // "Show what and why" opens the match tab with the reverted changes and their reasons.
    await userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) }).click(screen.getByRole('button', { name: t('tailoring:detail.showHonesty') }));
    expect(screen.getByRole('tab', { name: t('tailoring:detail.tabs.match') })).toHaveAttribute('aria-selected', 'true');
    const honesty = screen.getByRole('region', { name: t('tailoring:honesty.title') });
    expect(within(honesty).getByText(`${t('tailoring:honesty.rules.new_number')} ${t('tailoring:honesty.values', { values: '70' })}`)).toBeInTheDocument();
    expect(within(honesty).getByText(t('tailoring:honesty.proposed', { text: 'Cut latency by 70%.' }))).toBeInTheDocument();
    expect(within(honesty).getByText(t('tailoring:honesty.kept', { text: 'Cut latency by 40%.' }))).toBeInTheDocument();
    expect(within(honesty).getByText(`${t('tailoring:honesty.rules.skill_not_in_cv')} ${t('tailoring:honesty.values', { values: 'Kubernetes' })}`)).toBeInTheDocument();

    expect(screen.getByRole('meter', { name: t('tailoring:match.score') })).toHaveAttribute('aria-valuenow', '67');
    const requirements = screen.getByRole('region', { name: t('tailoring:match.requirements') });
    expect(within(requirements).getByText(t('tailoring:match.evidence', { items: 'Senior Backend Engineer, Example Payments Ltd.' }))).toBeInTheDocument();
    expect(within(requirements).getByText(t('tailoring:match.gap'))).toBeInTheDocument();
  });

  it('says when nothing was reverted', async () => {
    stubTailoring(() => tailoring(1, { honesty_report: { checked: true, rejected_changes: [], user_unverified: [] } }));
    renderPage(<TailoringPage />, detailPath);
    expect(await screen.findByText(t('tailoring:detail.honestyNone'))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('tailoring:detail.showHonesty') })).not.toBeInTheDocument();
  });

  it('shows why a tailoring failed and runs it again', async () => {
    let current = tailoring(1, { status: 'failed', error_code: 'AI_TIMEOUT', document: undefined, match: undefined, honesty_report: undefined });
    const calls = stubTailoring(() => current, {
      'POST /api/v1/tailorings/:id/retry': () => {
        current = { ...current, status: 'pending', error_code: undefined };
        return json(current, 202);
      },
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    expect(await screen.findByText(t('tailoring:detail.failed'))).toBeInTheDocument();
    expect(screen.getByText(t('errors:status.AI_TIMEOUT'))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('tailoring:detail.retry') }));
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'POST').map((c) => c.path)).toEqual([`/api/v1/tailorings/${id}/retry`]);
    });
    expect(await screen.findByRole('status')).toHaveTextContent(t('tailoring:detail.working', { title: 'Senior Go Developer' }));
  });

  it('saves the owner’s edits with the revision they started from, and reports a conflict', async () => {
    let conflict = false;
    let current = tailoring(1);
    const calls = stubTailoring(() => current, {
      'PUT /api/v1/tailorings/:id/document': ({ body }) => {
        if (conflict) return apiError('TAILORING_REVISION_CONFLICT', 5003, 409);
        const saved = body as Schemas['SaveTailoredDocument'];
        current = { ...current, document: saved.document, revision: current.revision + 1 };
        return json({ revision: current.revision, updated_at: '2026-11-28T10:00:00Z', honesty_report: current.honesty_report });
      },
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    const editor = await screen.findByRole('region', { name: t('tailoring:editor.title') });
    const save = within(editor).getByRole('button', { name: t('tailoring:editor.save') });
    expect(save).toBeDisabled();

    fill(within(editor).getByRole('textbox', { name: t('tailoring:editor.summary') }), 'Builds calm, observable Go services.');
    // The job the tailoring left out is put back.
    await user.click(within(editor).getByRole('switch', { name: t('tailoring:editor.shown', { name: 'Backend Engineer, Example Shop Kft.' }) }));
    expect(within(editor).getByText(t('tailoring:editor.unsaved'))).toBeInTheDocument();
    await user.click(save);
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(1);
    });
    const body = calls.find((c) => c.method === 'PUT')?.body as Schemas['SaveTailoredDocument'];
    expect(body.revision).toBe(1);
    expect(body.document.basics.summary).toBe('Builds calm, observable Go services.');
    expect(body.document.work.map((w) => w.company)).toEqual(['Example Payments Ltd.', 'Example Shop Kft.']);
    expect(await screen.findByText(t('tailoring:editor.saved'))).toBeInTheDocument();

    // The editor reloads with the new revision; a stale save gets the conflict notice.
    conflict = true;
    await waitFor(() => {
      expect(screen.getByTitle(t('tailoring:preview.frameTitle'))).toHaveAttribute('data-revision', '2');
    });
    const reloaded = screen.getByRole('region', { name: t('tailoring:editor.title') });
    expect(within(reloaded).getByRole('textbox', { name: t('tailoring:editor.summary') })).toHaveValue('Builds calm, observable Go services.');
    expect(within(reloaded).getByRole('button', { name: t('tailoring:editor.save') })).toBeDisabled();
    fill(within(reloaded).getByRole('textbox', { name: t('tailoring:editor.headline') }), 'Go Engineer');
    await user.click(within(reloaded).getByRole('button', { name: t('tailoring:editor.save') }));
    expect(await within(reloaded).findByText(t('tailoring:editor.conflict'))).toBeInTheDocument();
    expect((calls.filter((c) => c.method === 'PUT')[1]?.body as Schemas['SaveTailoredDocument']).revision).toBe(2);
    expect(within(reloaded).getByRole('button', { name: t('tailoring:editor.reload') })).toBeInTheDocument();
  });

  it('lists the owner’s own additions that the main CV does not have', async () => {
    stubTailoring(() =>
      tailoring(1, {
        honesty_report: {
          checked: true,
          rejected_changes: [],
          user_unverified: [{ rule: 'new_number', section: 'basics', field: 'summary', after: 'Ten years of Go.', values: ['10'] }],
        },
      }),
    );
    renderPage(<TailoringPage />, detailPath);
    const unverified = await screen.findByRole('region', { name: t('tailoring:honesty.userTitle') });
    expect(within(unverified).getByText(t('tailoring:honesty.proposed', { text: 'Ten years of Go.' }))).toBeInTheDocument();
    expect(within(unverified).getByText(t('tailoring:honesty.sections.basics'))).toBeInTheDocument();
  });

  it('compares the tailored CV with the main CV entry by entry', async () => {
    stubTailoring(() => tailoring(1));
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await user.click(await screen.findByRole('tab', { name: t('tailoring:detail.tabs.compare') }));
    const rephrased = screen.getByRole('article', { name: 'Senior Backend Engineer, Example Payments Ltd.' });
    expect(within(rephrased).getByText('API', { exact: false, selector: 'ins' })).toBeInTheDocument();
    const leftOut = screen.getByRole('article', { name: 'Backend Engineer, Example Shop Kft.' });
    expect(within(leftOut).getByText(t('tailoring:compare.leftOut'))).toBeInTheDocument();
  });

  it('downloads the tailored CV under the name the backend gives it', async () => {
    const calls = stubTailoring(() => tailoring(1), {
      'GET /api/v1/tailorings/:id/export': () =>
        new Response('%PDF-1.7', {
          headers: {
            'Content-Type': 'application/pdf',
            'Content-Disposition': `attachment; filename="Jordan Sample - Acme Example Kft - Senior Go Developer.pdf"; filename*=UTF-8''Jordan%20Sample%20-%20Acme%20Example%20Kft%20-%20Senior%20Go%20Developer.pdf`,
          },
        }),
    });
    const created = vi.fn(() => 'blob:tailored');
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: created });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
    const names: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      names.push(this.download);
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await user.click(await screen.findByRole('button', { name: t('tailoring:downloads.pdf') }));
    await waitFor(() => {
      expect(names).toEqual(['Jordan Sample - Acme Example Kft - Senior Go Developer.pdf']);
    });
    const exported = calls.find((c) => c.path.endsWith('/export'));
    expect(exported?.query.get('format')).toBe('pdf');
    expect(created).toHaveBeenCalledTimes(1);
  });

  it('writes a cover letter, follows it, and saves the owner’s edits', async () => {
    let current = tailoring(1);
    const calls = stubTailoring(() => current, {
      'POST /api/v1/tailorings/:id/cover-letter': () => {
        current = { ...current, cover_letter: coverLetter({ status: 'running', revision: 0, content: undefined, honesty_report: undefined }) };
        return json(current, 202);
      },
      'PUT /api/v1/tailorings/:id/cover-letter': ({ body }) => {
        const saved = body as Schemas['SaveCoverLetter'];
        current = { ...current, cover_letter: coverLetter({ revision: saved.revision + 1, content: saved.content }) };
        return json({ revision: saved.revision + 1, updated_at: '2026-11-28T10:00:00Z' });
      },
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await user.click(await screen.findByRole('tab', { name: t('tailoring:detail.tabs.letter') }));
    await user.click(screen.getByLabelText(t('tailoring:letter.tone'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('tailoring:letter.tones.friendly') }));
    await user.click(screen.getByRole('button', { name: t('tailoring:letter.write') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ tone: 'friendly', length: 'medium' });
    });
    expect(await screen.findByText(t('tailoring:letter.working'))).toBeInTheDocument();

    // The job finishes; the next poll shows the letter, with what was removed from it.
    current = {
      ...current,
      cover_letter: coverLetter({
        honesty_report: {
          checked: true,
          rejected_changes: [{ rule: 'new_number', section: 'cover_letter', after: 'I led 12 engineers.', values: ['12'] }],
          user_unverified: [],
        },
      }),
    };
    await tick();
    const body = await screen.findByRole('textbox', { name: t('tailoring:letter.paragraphs') });
    expect(body).toHaveValue('I build calm Go services.\n\nI cut latency by 40%.');
    const removed = screen.getByRole('region', { name: t('tailoring:honesty.letterTitle') });
    expect(within(removed).getByText(t('tailoring:honesty.proposed', { text: 'I led 12 engineers.' }))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('tailoring:letter.writeNew') })).toBeInTheDocument();

    fill(body, 'I build calm Go services.\n\n\nThank you for reading.');
    await user.click(screen.getByRole('button', { name: t('tailoring:letter.save') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
        revision: 1,
        content: {
          greeting: 'Dear Hiring Team,',
          paragraphs: ['I build calm Go services.', 'Thank you for reading.'],
          closing: 'Kind regards,',
          signature: 'Jordan Sample',
        },
      });
    });
    expect(await screen.findByText(t('tailoring:letter.saved'))).toBeInTheDocument();
  });

  it('explains how to set AI up when the letter cannot be written without it', async () => {
    stubTailoring(() => tailoring(1), {
      'POST /api/v1/tailorings/:id/cover-letter': () => apiError('AI_NOT_CONFIGURED', 1101, 503),
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await user.click(await screen.findByRole('tab', { name: t('tailoring:detail.tabs.letter') }));
    await user.click(screen.getByRole('button', { name: t('tailoring:letter.write') }));
    expect(await screen.findByText(t('tailoring:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('tailoring:ai.openAbout') })).toHaveAttribute('href', '/about');
  });

  it('says so when the tailoring does not exist', async () => {
    stubApi({ 'GET /api/v1/tailorings/:id': () => apiError('TAILORING_NOT_FOUND', 5001, 404) });
    renderPage(<TailoringPage />, detailPath);
    expect(await screen.findByText(t('errors:status.TAILORING_NOT_FOUND'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('tailoring:detail.back') })).toHaveAttribute('href', '/tailoring');
  });
});
