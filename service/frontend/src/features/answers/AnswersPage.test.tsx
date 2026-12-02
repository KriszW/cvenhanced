import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { fill } from '@/test/listings';
import { renderPage } from '@/test/render';
import AnswersPage from './AnswersPage';
import { draftProblems, draftToWire, emptyDraft } from './model';

const t = i18next.t.bind(i18next);

function answerId(n: number): string {
  return `0193b3a4-6f3e-7c2a-9d1e-a${String(n).padStart(11, '0')}`;
}

function answer(n: number, overrides: Partial<Schemas['Answer']> = {}): Schemas['Answer'] {
  return {
    id: answerId(n),
    question: `Question ${n}?`,
    answer: `Answer ${n}.`,
    tags: [],
    origin: 'manual',
    was_ai_draft: false,
    times_used: 0,
    created_at: '2026-11-20T09:00:00Z',
    updated_at: '2026-11-21T09:00:00Z',
    ...overrides,
  };
}

function page(items: Schemas['Answer'][], next: string | null = null) {
  return json({ items, next_cursor: next });
}

function row(question: string): HTMLElement {
  return within(screen.getByRole('list', { name: t('answers:list.label') })).getByRole('listitem', { name: question });
}

describe('the answer library', () => {
  it('explains what autofill fills and what it never fills', async () => {
    stubApi({ 'GET /api/v1/autofill/answers': () => page([]) });
    renderPage(<AnswersPage />, '/answers');
    expect(await screen.findByRole('heading', { level: 1, name: t('answers:title') })).toBeInTheDocument();
    const how = screen.getByRole('region', { name: t('answers:how.title') });
    const never = within(how).getByRole('list', { name: t('answers:how.never.title') });
    expect(within(never).getByText(t('answers:how.never.sensitive'))).toBeInTheDocument();
    expect(within(never).getByText(t('answers:how.never.consent'))).toBeInTheDocument();
    expect(within(never).getByText(t('answers:how.never.submit'))).toBeInTheDocument();
    const filled = within(how).getByRole('list', { name: t('answers:how.filled.title') });
    expect(within(filled).getAllByRole('listitem')).toHaveLength(5);
    expect(await screen.findByText(t('answers:list.empty'))).toBeInTheDocument();
  });

  it('lists the saved answers and tells the ones from the extension apart', async () => {
    stubApi({
      'GET /api/v1/autofill/answers': () =>
        page([
          answer(2, {
            question: 'How did you hear about us?',
            answer: 'From a colleague.',
            origin: 'learned',
            was_ai_draft: true,
            language: 'en',
            source_host: 'careers.example.com',
            times_used: 3,
            last_used_at: '2026-11-27T10:00:00Z',
          }),
          answer(1, { question: 'Why this team?', tags: ['motivation'], language: undefined }),
        ]),
    });
    renderPage(<AnswersPage />, '/answers');
    expect(await screen.findByRole('list', { name: t('answers:list.label') })).toBeInTheDocument();

    const learned = row('How did you hear about us?');
    expect(within(learned).getByText('From a colleague.')).toBeInTheDocument();
    expect(within(learned).getByText(t('answers:list.learned'))).toBeInTheDocument();
    expect(within(learned).getByText(t('answers:list.aiDraft'))).toBeInTheDocument();
    expect(within(learned).getByText('English')).toBeInTheDocument();
    expect(within(learned).getByText(t('answers:list.used', { count: 3 }))).toBeInTheDocument();
    expect(within(learned).getByText(t('answers:list.learnedOn', { host: 'careers.example.com' }))).toBeInTheDocument();

    const manual = row('Why this team?');
    expect(within(manual).getByText(t('answers:list.manual'))).toBeInTheDocument();
    expect(within(manual).getByText(t('answers:list.anyLanguage'))).toBeInTheDocument();
    expect(within(manual).getByText('motivation')).toBeInTheDocument();
    expect(within(manual).getByText(t('answers:list.neverUsed'))).toBeInTheDocument();
    expect(within(manual).queryByText(t('answers:list.aiDraft'))).not.toBeInTheDocument();
  });

  it('searches the answers and says when nothing matches', async () => {
    const calls = stubApi({
      'GET /api/v1/autofill/answers': ({ query }) => (query.get('q') ? page([]) : page([answer(1)])),
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    expect(await screen.findByRole('listitem', { name: 'Question 1?' })).toBeInTheDocument();
    await user.type(screen.getByRole('searchbox', { name: t('answers:search.label') }), '  salary ');
    expect(await screen.findByText(t('answers:list.noMatch'))).toBeInTheDocument();
    expect(calls.map((c) => c.query.get('q'))).toEqual([null, 'salary']);
    expect(calls.every((c) => c.query.get('limit') === '20')).toBe(true);
  });

  it('loads the next page with the cursor', async () => {
    const calls = stubApi({
      'GET /api/v1/autofill/answers': ({ query }) =>
        query.get('before') ? page([answer(1)]) : page([answer(2)], 'cursor-2'),
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    await user.click(await screen.findByRole('button', { name: t('actions.loadMore') }));
    expect(await screen.findByRole('listitem', { name: 'Question 1?' })).toBeInTheDocument();
    expect(screen.getByRole('listitem', { name: 'Question 2?' })).toBeInTheDocument();
    expect(calls.map((c) => c.query.get('before'))).toEqual([null, 'cursor-2']);
    expect(screen.queryByRole('button', { name: t('actions.loadMore') })).not.toBeInTheDocument();
  });

  it('adds an answer after checking it, and refreshes the list', async () => {
    let saved: Schemas['Answer'][] = [];
    const calls = stubApi({
      'GET /api/v1/autofill/answers': () => page(saved),
      'POST /api/v1/autofill/answers': ({ body }) => {
        const b = body as Schemas['SaveAnswer'];
        saved = [answer(1, { question: b.question, answer: b.answer, language: b.language, tags: b.tags ?? [] })];
        return json(saved[0], 201);
      },
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    await user.click(await screen.findByRole('button', { name: t('answers:add') }));
    const dialog = await screen.findByRole('dialog', { name: t('answers:form.addTitle') });

    // Nothing is sent while a required field is empty.
    await user.click(within(dialog).getByRole('button', { name: t('answers:form.save') }));
    expect(within(dialog).getAllByText(t('answers:form.required'))).toHaveLength(2);
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(0);

    fill(within(dialog).getByRole('textbox', { name: t('answers:form.question') }), '  Why do you want to join us? ');
    fill(within(dialog).getByRole('textbox', { name: t('answers:form.answer') }), 'Calm, observable services.');
    await user.click(within(dialog).getByLabelText(t('answers:form.language'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: 'English' }));
    await user.type(within(dialog).getByLabelText(t('answers:form.tags'), { selector: 'input' }), 'motivation{enter}');
    await user.click(within(dialog).getByRole('button', { name: t('answers:form.save') }));

    await waitFor(() => {
      expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
        question: 'Why do you want to join us?',
        answer: 'Calm, observable services.',
        language: 'en',
        tags: ['motivation'],
      });
    });
    expect(await screen.findByText(t('answers:form.saved'))).toBeInTheDocument();
    expect(await screen.findByRole('listitem', { name: 'Why do you want to join us?' })).toBeInTheDocument();
    expect(screen.queryByRole('dialog', { name: t('answers:form.addTitle') })).not.toBeInTheDocument();
  });

  it('refuses a sensitive question with the reason, and keeps what was typed', async () => {
    stubApi({
      'GET /api/v1/autofill/answers': () => page([]),
      'POST /api/v1/autofill/answers': () => apiError('AUTOFILL_SENSITIVE_QUESTION', 6003, 422),
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    await user.click(await screen.findByRole('button', { name: t('answers:add') }));
    const dialog = await screen.findByRole('dialog', { name: t('answers:form.addTitle') });
    fill(within(dialog).getByRole('textbox', { name: t('answers:form.question') }), 'What is your gender?');
    fill(within(dialog).getByRole('textbox', { name: t('answers:form.answer') }), 'Prefer not to say');
    await user.click(within(dialog).getByRole('button', { name: t('answers:form.save') }));
    expect(await within(dialog).findByText(t('errors:status.AUTOFILL_SENSITIVE_QUESTION'))).toBeInTheDocument();
    expect(within(dialog).getByRole('textbox', { name: t('answers:form.question') })).toHaveValue('What is your gender?');
  });

  it('says when the question has a saved answer already', async () => {
    stubApi({
      'GET /api/v1/autofill/answers': () => page([]),
      'POST /api/v1/autofill/answers': () => apiError('AUTOFILL_ANSWER_EXISTS', 6002, 409),
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    await user.click(await screen.findByRole('button', { name: t('answers:add') }));
    const dialog = await screen.findByRole('dialog', { name: t('answers:form.addTitle') });
    fill(within(dialog).getByRole('textbox', { name: t('answers:form.question') }), 'Why us?');
    fill(within(dialog).getByRole('textbox', { name: t('answers:form.answer') }), 'Because.');
    await user.click(within(dialog).getByRole('button', { name: t('answers:form.save') }));
    expect(await within(dialog).findByText(t('errors:status.AUTOFILL_ANSWER_EXISTS'))).toBeInTheDocument();
  });

  it('edits an answer, starting from what is saved', async () => {
    const calls = stubApi({
      'GET /api/v1/autofill/answers': () => page([answer(1, { language: 'hu', tags: ['salary'] })]),
      'PUT /api/v1/autofill/answers/:id': ({ body }) => json(answer(1, body as Schemas['SaveAnswer'])),
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    await user.click(await screen.findByRole('button', { name: t('answers:list.editLabel', { question: 'Question 1?' }) }));
    const dialog = await screen.findByRole('dialog', { name: t('answers:form.editTitle') });
    expect(within(dialog).getByRole('textbox', { name: t('answers:form.question') })).toHaveValue('Question 1?');
    expect(within(dialog).getByLabelText(t('answers:form.language'), { selector: 'input' })).toHaveValue('Hungarian');
    fill(within(dialog).getByRole('textbox', { name: t('answers:form.answer') }), 'A better answer.');
    await user.click(within(dialog).getByLabelText(t('answers:form.language'), { selector: 'input' }));
    await user.click(await screen.findByRole('option', { name: t('answers:form.anyLanguage') }));
    await user.click(within(dialog).getByRole('button', { name: t('answers:form.save') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ question: 'Question 1?', answer: 'A better answer.', tags: ['salary'] });
    });
    expect(calls.find((c) => c.method === 'PUT')?.path).toBe(`/api/v1/autofill/answers/${answerId(1)}`);
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: t('answers:form.editTitle') })).not.toBeInTheDocument();
    });
  });

  it('removes an answer only after it is confirmed', async () => {
    let saved = [answer(1), answer(2)];
    const calls = stubApi({
      'GET /api/v1/autofill/answers': () => page(saved),
      'DELETE /api/v1/autofill/answers/:id': ({ path }) => {
        saved = saved.filter((a) => !path.endsWith(a.id));
        return noContent();
      },
    });
    const user = userEvent.setup();
    renderPage(<AnswersPage />, '/answers');
    await user.click(await screen.findByRole('button', { name: t('answers:list.retireLabel', { question: 'Question 2?' }) }));
    let dialog = await screen.findByRole('dialog', { name: t('answers:retire.title') });
    await user.click(within(dialog).getByRole('button', { name: t('actions.cancel') }));
    expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(0);

    await user.click(screen.getByRole('button', { name: t('answers:list.retireLabel', { question: 'Question 2?' }) }));
    dialog = await screen.findByRole('dialog', { name: t('answers:retire.title') });
    expect(within(dialog).getByText(t('answers:retire.body', { question: 'Question 2?' }))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: t('answers:retire.confirm') }));
    await waitFor(() => {
      expect(screen.queryByRole('listitem', { name: 'Question 2?' })).not.toBeInTheDocument();
    });
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual([`/api/v1/autofill/answers/${answerId(2)}`]);
    expect(screen.getByRole('listitem', { name: 'Question 1?' })).toBeInTheDocument();
    expect(await screen.findByText(t('answers:retire.done'))).toBeInTheDocument();
  });

  it('shows why the answers could not be loaded', async () => {
    stubApi({ 'GET /api/v1/autofill/answers': () => apiError('INTERNAL', 1500, 500) });
    renderPage(<AnswersPage />, '/answers');
    expect(await screen.findByRole('button', { name: t('actions.retry') })).toBeInTheDocument();
  });
});

describe('an answer draft', () => {
  it('counts characters as the API does and checks the tags', () => {
    const emoji = '👍'.repeat(1000);
    expect(draftProblems({ ...emptyDraft(), question: emoji, answer: 'x' })).toEqual({});
    expect(draftProblems({ ...emptyDraft(), question: `${emoji}x`, answer: 'x' })).toEqual({ question: { key: 'tooLong', max: 1000 } });
    expect(draftProblems({ ...emptyDraft(), question: '  ', answer: '' })).toEqual({
      question: { key: 'required' },
      answer: { key: 'required' },
    });
    const tags = Array.from({ length: 21 }, (_, i) => `t${i}`);
    expect(draftProblems({ question: 'q', answer: 'a', language: '', tags }).tags).toEqual({ key: 'tagsTooMany', max: 20 });
    expect(draftProblems({ question: 'q', answer: 'a', language: '', tags: ['x'.repeat(51)] }).tags).toEqual({ key: 'tooLong', max: 50 });
  });

  it('sends trimmed text and leaves an unset language out', () => {
    expect(draftToWire({ question: ' q ', answer: ' a ', language: '', tags: [' x ', ''] })).toEqual({ question: 'q', answer: 'a', tags: ['x'] });
  });
});
