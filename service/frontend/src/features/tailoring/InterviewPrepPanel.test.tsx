import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { json, stubApi, type StubCall } from '@/test/api';
import { fill } from '@/test/listings';
import { renderPage } from '@/test/render';
import { tailoring, tailoringId, workId } from '@/test/tailoring';
import { notesAutosaveMs } from './components/PrepNotes';
import { pollMs } from './queries';
import TailoringPage from './TailoringPage';

const t = i18next.t.bind(i18next);
const id = tailoringId(1);
const detailPath = `/tailoring?id=${id}`;
const prepId = '0193b3a4-6f3e-7c2a-9d1e-7b0000000001';
const q1 = '0193b3a4-6f3e-7c2a-9d1e-7c0000000001';
const q2 = '0193b3a4-6f3e-7c2a-9d1e-7c0000000002';
const q3 = '0193b3a4-6f3e-7c2a-9d1e-7c0000000003';

const info = { name: 'cvenhanced', version: '1', commit: 'abc', env: 'test', login_enabled: false, owner_mode: true, ai_configured: true, ai_provider: 'fake' };

function prep(overrides: Partial<Schemas['InterviewPrep']> = {}): Schemas['InterviewPrep'] {
  return {
    id: prepId,
    tailoring_id: id,
    version: 1,
    status: 'ready',
    focus: ['technical'],
    count: 12,
    language: 'en',
    questions: [
      {
        id: q1,
        category: 'technical',
        question: 'How did you make the payment API faster?',
        why_they_ask: 'The role owns latency-sensitive services.',
        talking_points: [{ text: 'Cut p95 latency by 40%.', evidence_item_ids: [workId] }],
        answer_outline: 'Situation: a slow API. Result: 40% faster.',
        notes: '',
        answer_draft: '',
      },
      {
        id: q2,
        category: 'gap',
        question: 'This team writes Rust. How would you get there?',
        why_they_ask: 'Your CV does not show Rust.',
        talking_points: [],
        gap_requirement: 'Rust',
        gap_strategy: 'I have not used Rust in production; I have built the same services in Go.',
        notes: 'Keep it short.',
        answer_draft: '',
      },
      {
        id: q3,
        category: 'behavioural',
        question: 'Tell me about someone you mentored.',
        why_they_ask: 'Seniors grow others.',
        talking_points: [],
        notes: '',
        answer_draft: '',
      },
    ],
    questions_to_ask_them: ['How is on-call shared?'],
    checklist: [
      { text: 'Re-read the listing.', checked: false },
      { text: 'Test the video call.', checked: false },
    ],
    honesty_report: {
      checked: true,
      dropped: [{ rule: 'new_number', field: 'questions/0/talking_points/1', question: 'How did you make the payment API faster?', text: 'Cut latency by 90%.', values: ['90'] }],
    },
    created_at: '2026-11-28T09:30:00Z',
    updated_at: '2026-11-28T09:31:00Z',
    completed_at: '2026-11-28T09:31:00Z',
    ...overrides,
  };
}

function stubPrep(next: () => Schemas['InterviewPrepLatest'], extra: Parameters<typeof stubApi>[0] = {}, aiConfigured = true): StubCall[] {
  return stubApi({
    ...extra,
    'GET /api/v1/info': () => json({ ...info, ai_configured: aiConfigured, ai_provider: aiConfigured ? 'fake' : null }),
    'GET /api/v1/tailorings/:id/preview': () => new Response('<!doctype html><html><body></body></html>', { headers: { 'Content-Type': 'text/html' } }),
    'GET /api/v1/tailorings/:id/interview-prep': () => json(next()),
    'GET /api/v1/tailorings/:id': () => json(tailoring(1)),
  });
}

async function tick(ms = pollMs + 50) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

async function openTab(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('tab', { name: t('tailoring:detail.tabs.prep') }));
}

describe('the interview prep tab', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('writes a preparation with a focus and follows it until it is ready', async () => {
    let latest: Schemas['InterviewPrepLatest'] = { version_count: 0 };
    const calls = stubPrep(() => latest, {
      'POST /api/v1/tailorings/:id/interview-prep': () => {
        latest = { prep: prep({ status: 'pending', questions: [], questions_to_ask_them: [], checklist: [], honesty_report: undefined }), version_count: 1 };
        return json(latest.prep, 202);
      },
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    await user.click(await screen.findByLabelText(t('tailoring:prep.categories.technical')));
    await user.click(screen.getByText(t('tailoring:prep.generate')));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ focus: ['technical'], count: 12 });
    });
    expect(await screen.findByText(t('tailoring:prep.working'))).toBeInTheDocument();

    latest = { prep: prep(), version_count: 1 };
    await tick();
    expect(await screen.findByText(t('tailoring:prep.categories.technical'), { selector: 'h2' })).toBeInTheDocument();
    expect(screen.queryByText(t('tailoring:prep.working'))).not.toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.generateNew'))).toBeInTheDocument();
  });

  it('shows the questions by category with their talking points, and what the honesty check dropped', async () => {
    stubPrep(() => ({ prep: prep(), version_count: 1 }));
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    const technical = (await screen.findByText(t('tailoring:prep.categories.technical'), { selector: 'h2' })).closest('section')!;
    expect(screen.getByText(t('tailoring:prep.categories.gap'), { selector: 'h2' })).toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.categories.behavioural'), { selector: 'h2' })).toBeInTheDocument();
    await user.click(within(technical).getByRole('button', { name: 'How did you make the payment API faster?' }));
    expect(within(technical).getByText('The role owns latency-sensitive services.')).toBeInTheDocument();
    expect(within(technical).getByText(t('tailoring:prep.from', { items: 'Senior Backend Engineer, Example Payments Ltd.' }))).toBeInTheDocument();
    expect(within(technical).getByText('Situation: a slow API. Result: 40% faster.')).toBeInTheDocument();

    // What the honesty check dropped, and why.
    const questions = screen.getByText(t('tailoring:prep.questionsTitle'), { selector: 'h2' }).closest('section')!;
    expect(within(questions).getByText(t('tailoring:prep.honesty', { count: 1 }))).toBeInTheDocument();
    await user.click(within(questions).getByRole('button', { name: t('tailoring:prep.showHonesty') }));
    const dropped = within(questions).getByRole('list', { name: t('tailoring:prep.droppedTitle') });
    expect(within(dropped).getByText(`${t('tailoring:prep.rules.new_number')} ${t('tailoring:honesty.values', { values: '90' })}`)).toBeInTheDocument();
    expect(within(dropped).getByText(t('tailoring:prep.dropped', { text: 'Cut latency by 90%.' }))).toBeInTheDocument();
    expect(screen.getByText('How is on-call shared?')).toBeInTheDocument();
  });

  it('saves the owner’s notes a moment after the last change', async () => {
    const calls = stubPrep(() => ({ prep: prep(), version_count: 1 }), {
      'PUT /api/v1/tailorings/:id/interview-prep/questions/:qid/notes': () =>
        json({ prep_id: prepId, question_id: q2, updated_at: '2026-11-28T10:00:00Z' }),
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    const gap = (await screen.findByText(t('tailoring:prep.categories.gap'), { selector: 'h2' })).closest('section')!;
    await user.click(within(gap).getByRole('button', { name: 'This team writes Rust. How would you get there?' }));
    expect(within(gap).getByText(t('tailoring:prep.gapRequirement', { requirement: 'Rust' }))).toBeInTheDocument();
    const notes = within(gap).getByRole('textbox', { name: t('tailoring:prep.notes') });
    expect(notes).toHaveValue('Keep it short.');
    fill(notes, 'Keep it short. Name the Go services.');
    fill(within(gap).getByRole('textbox', { name: t('tailoring:prep.answerDraft') }), 'I have not used Rust yet.');
    expect(within(gap).getByText(t('tailoring:prep.notesStatus.unsaved'))).toBeInTheDocument();
    await tick(notesAutosaveMs - 200);
    expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(0);
    await tick(400);
    await waitFor(() => {
      expect(within(gap).getByText(t('tailoring:prep.notesStatus.saved'))).toBeInTheDocument();
    });
    const puts = calls.filter((c) => c.method === 'PUT');
    expect(puts).toHaveLength(1);
    expect(puts[0]?.path).toBe(`/api/v1/tailorings/${id}/interview-prep/questions/${q2}/notes`);
    expect(puts[0]?.body).toEqual({ notes: 'Keep it short. Name the Go services.', answer_draft: 'I have not used Rust yet.' });
  });

  it('practises one question at a time, the outline hidden until asked for', async () => {
    stubPrep(() => ({ prep: prep(), version_count: 1 }));
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    await user.click(await screen.findByText(t('tailoring:prep.practice.start')));
    const practice = screen.getByText(t('tailoring:prep.practice.title'), { selector: 'h2' }).closest('section')!;
    // In the list's order: technical, behavioural, gap.
    expect(within(practice).getByText(t('tailoring:prep.practice.position', { current: 1, total: 3 }))).toBeInTheDocument();
    expect(within(practice).getByRole('heading', { level: 3, name: 'How did you make the payment API faster?' })).toBeInTheDocument();
    const show = within(practice).getByRole('button', { name: t('tailoring:prep.practice.show') });
    expect(show).toHaveAttribute('aria-expanded', 'false');
    expect(within(practice).queryByText('Situation: a slow API. Result: 40% faster.')).not.toBeInTheDocument();
    expect(within(practice).getByRole('button', { name: t('tailoring:prep.practice.previous') })).toBeDisabled();
    await user.click(show);
    expect(within(practice).getByText('Situation: a slow API. Result: 40% faster.')).toBeInTheDocument();
    expect(within(practice).getByRole('button', { name: t('tailoring:prep.practice.hide') })).toHaveAttribute('aria-expanded', 'true');

    await user.click(within(practice).getByRole('button', { name: t('tailoring:prep.practice.next') }));
    expect(within(practice).getByText(t('tailoring:prep.practice.position', { current: 2, total: 3 }))).toBeInTheDocument();
    const heading = within(practice).getByRole('heading', { level: 3, name: 'Tell me about someone you mentored.' });
    expect(heading).toHaveFocus();
    expect(within(practice).getByRole('button', { name: t('tailoring:prep.practice.show') })).toHaveAttribute('aria-expanded', 'false');

    // The arrow keys move too, outside the text fields.
    fireEvent.keyDown(heading, { key: 'ArrowRight' });
    expect(within(practice).getByRole('heading', { level: 3, name: 'This team writes Rust. How would you get there?' })).toBeInTheDocument();
    expect(within(practice).getByRole('button', { name: t('tailoring:prep.practice.next') })).toBeDisabled();
    fireEvent.keyDown(within(practice).getByRole('textbox', { name: t('tailoring:prep.notes') }), { key: 'ArrowLeft' });
    expect(within(practice).getByText(t('tailoring:prep.practice.position', { current: 3, total: 3 }))).toBeInTheDocument();
    fireEvent.keyDown(within(practice).getByRole('heading', { level: 3 }), { key: 'ArrowLeft' });
    expect(within(practice).getByText(t('tailoring:prep.practice.position', { current: 2, total: 3 }))).toBeInTheDocument();

    await user.click(within(practice).getByRole('button', { name: t('tailoring:prep.practice.end') }));
    expect(screen.queryByText(t('tailoring:prep.practice.title'), { selector: 'h2' })).not.toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.categories.technical'), { selector: 'h2' })).toBeInTheDocument();
  });

  it('saves the ticked checklist entries', async () => {
    const calls = stubPrep(() => ({ prep: prep(), version_count: 1 }), {
      'PUT /api/v1/tailorings/:id/interview-prep/checklist': () => json({ prep_id: prepId, updated_at: '2026-11-28T10:00:00Z' }),
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    const checklist = (await screen.findByText(t('tailoring:prep.checklist'), { selector: 'h2' })).closest('section')!;
    await user.click(within(checklist).getByRole('checkbox', { name: 'Test the video call.' }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ prep_id: prepId, checked: [false, true] });
    });
    expect(within(checklist).getByRole('checkbox', { name: 'Test the video call.' })).toBeChecked();
  });

  it('downloads the preparation of the version shown', async () => {
    const calls = stubPrep(() => ({ prep: prep({ version: 2 }), version_count: 2 }), {
      'GET /api/v1/tailorings/:id/interview-prep/versions': () =>
        json({
          items: [
            { id: prepId, version: 2, status: 'ready', question_count: 3, created_at: '2026-11-28T10:30:00Z' },
            { id: tailoringId(9), version: 1, status: 'ready', question_count: 12, created_at: '2026-11-28T09:30:00Z' },
          ],
          next_cursor: null,
        }),
      'GET /api/v1/tailorings/:id/interview-prep/export': () =>
        new Response('%PDF-1.7', {
          headers: { 'Content-Type': 'application/pdf', 'Content-Disposition': 'attachment; filename="Jordan Sample - Interview preparation.pdf"' },
        }),
    });
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: vi.fn(() => 'blob:prep') });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
    const names: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      names.push(this.download);
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    const questions = (await screen.findByText(t('tailoring:prep.questionsTitle'), { selector: 'h2' })).closest('section')!;
    expect(await screen.findByLabelText(t('tailoring:prep.version'), { selector: 'input' })).toBeInTheDocument();
    await user.click(within(questions).getByRole('button', { name: t('tailoring:downloads.pdf') }));
    await waitFor(() => {
      expect(names).toEqual(['Jordan Sample - Interview preparation.pdf']);
    });
    const exported = calls.find((c) => c.path.endsWith('/interview-prep/export'));
    expect(exported?.query.get('format')).toBe('pdf');
    expect(exported?.query.get('version')).toBe('2');
  });

  it('shows the basic set without AI, worded from its codes', async () => {
    stubPrep(
      () => ({ version_count: 0 }),
      {
        'GET /api/v1/tailorings/:id/interview-prep/basic': () =>
          json({
            tailoring_id: id,
            questions: [
              {
                id: 'requirement-1',
                category: 'technical',
                code: 'experience_with',
                params: { requirement: 'Go and PostgreSQL' },
                evidence_item_ids: [workId],
                hint_code: 'pick_an_example',
              },
              { id: 'gap-1', category: 'gap', code: 'gap', params: { requirement: 'Rust' }, evidence_item_ids: [], hint_code: 'gap_framing' },
              { id: 'standard-why_this_role', category: 'motivation', code: 'why_this_role', params: {}, evidence_item_ids: [], hint_code: 'motivation' },
            ],
            questions_to_ask_them: ['first_months'],
            checklist: ['reread_listing'],
          }),
      },
      false,
    );
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime.bind(vi) });
    renderPage(<TailoringPage />, detailPath);
    await openTab(user);
    expect(await screen.findByText(t('tailoring:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.queryByText(t('tailoring:prep.generate'))).not.toBeInTheDocument();
    expect(await screen.findByText(t('tailoring:prep.basic.title'))).toBeInTheDocument();
    const technical = screen.getByText(t('tailoring:prep.categories.technical')).closest('section')!;
    const question = t('tailoring:prep.basic.questions.experience_with', { requirement: 'Go and PostgreSQL' });
    await user.click(within(technical).getByRole('button', { name: question }));
    expect(within(technical).getByText('Senior Backend Engineer, Example Payments Ltd.')).toBeInTheDocument();
    expect(within(technical).getByText(t('tailoring:prep.basic.hints.pick_an_example'))).toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.basic.questions.why_this_role_general'))).toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.basic.questions.gap', { requirement: 'Rust' }))).toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.basic.ask.first_months'))).toBeInTheDocument();
    expect(screen.getByText(t('tailoring:prep.basic.checklist.reread_listing'))).toBeInTheDocument();
  });
});
