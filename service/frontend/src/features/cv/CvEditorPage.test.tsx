import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { mainCv, sampleDocument } from '@/test/cv';
import { apiError, json, stubApi, type StubCall } from '@/test/api';
import { renderPage } from '@/test/render';
import CvEditorPage from './CvEditorPage';
import { autosaveDelay } from './useAutosave';

const t = i18next.t.bind(i18next);

function html(body: string): Response {
  return new Response(`<!doctype html><html><body>${body}</body></html>`, { headers: { 'Content-Type': 'text/html' } });
}

function puts(calls: StubCall[]) {
  return calls.filter((c) => c.method === 'PUT' && c.path === '/api/v1/cv');
}

async function settle() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(autosaveDelay + 50);
  });
}

describe('CvEditorPage', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('starts from the sample and saves an edit by itself, with revision 0 first', async () => {
    let revision = 0;
    const calls = stubApi({
      'GET /api/v1/cv': () => json(mainCv()),
      'GET /api/v1/cv/preview': () => html(`<h1>revision ${String(revision)}</h1>`),
      'PUT /api/v1/cv': () => {
        revision += 1;
        return json({ revision, updated_at: '2026-11-28T09:00:00Z' });
      },
    });
    renderPage(<CvEditorPage />);
    expect(await screen.findByText(t('cv:sample.title'))).toBeInTheDocument();
    expect(screen.getByText(t('cv:status.sample'))).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(t('cv:fields.headline'), { exact: false }), {
      target: { value: 'Staff Engineer' },
    });
    expect(await screen.findByText(t('cv:status.pending'))).toBeInTheDocument();
    await settle();
    await waitFor(() => {
      expect(puts(calls)).toHaveLength(1);
    });
    const body = puts(calls)[0]?.body as { revision: number; document: { basics: { headline: string } } };
    expect(body.revision).toBe(0);
    expect(body.document.basics.headline).toBe('Staff Engineer');
    expect(
      await screen.findByText(
        t('cv:status.savedAt', {
          time: new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short' }).format(
            new Date('2026-11-28T09:00:00Z'),
          ),
        }),
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText(t('cv:sample.title'))).not.toBeInTheDocument();

    // The next save carries the new revision.
    fireEvent.change(screen.getByLabelText(t('cv:fields.headline'), { exact: false }), {
      target: { value: 'Staff Engineer II' },
    });
    await settle();
    await waitFor(() => {
      expect(puts(calls)).toHaveLength(2);
    });
    expect((puts(calls)[1]?.body as { revision: number }).revision).toBe(1);

    // The preview (a sandboxed srcdoc frame) shows the saved CV, again after each save.
    await userEvent
      .setup({ advanceTimers: vi.advanceTimersByTime })
      .click(screen.getByRole('tab', { name: t('cv:tabs.preview') }));
    const frame = await screen.findByTitle(t('cv:preview.frameTitle'));
    expect(frame).toHaveAttribute('sandbox', '');
    await waitFor(() => {
      expect(frame.getAttribute('srcdoc')).toContain('revision 2');
    });
  });

  it('does not send what the backend would refuse, and marks the field', async () => {
    const calls = stubApi({
      'GET /api/v1/cv': () => json(mainCv({ revision: 3, is_sample: false, updated_at: '2026-11-28T08:00:00Z' })),
      'GET /api/v1/cv/preview': () => html('cv'),
    });
    renderPage(<CvEditorPage />);
    const name = await screen.findByLabelText(t('cv:fields.name'), { exact: false });
    fireEvent.change(name, { target: { value: '   ' } });
    await settle();
    expect(screen.getByText(t('cv:status.invalid'))).toBeInTheDocument();
    expect(screen.getByText(t('cv:problems.required'))).toBeInTheDocument();
    expect(puts(calls)).toHaveLength(0);
  });

  it('offers a reload when the CV was changed elsewhere', async () => {
    let loads = 0;
    const calls = stubApi({
      'GET /api/v1/cv': () => {
        loads += 1;
        const doc = sampleDocument();
        doc.basics.headline = loads === 1 ? 'Old' : 'Saved elsewhere';
        return json(
          mainCv({
            document: doc,
            revision: loads === 1 ? 3 : 4,
            is_sample: false,
            updated_at: '2026-11-28T08:00:00Z',
          }),
        );
      },
      'GET /api/v1/cv/preview': () => html('cv'),
      'PUT /api/v1/cv': () => apiError('CV_REVISION_CONFLICT', 3001, 409),
    });
    renderPage(<CvEditorPage />);
    const headline = await screen.findByLabelText(t('cv:fields.headline'), { exact: false });
    fireEvent.change(headline, { target: { value: 'Mine' } });
    await settle();
    const alert = (await screen.findByText(t('cv:conflict.title'))).closest('[role="alert"]') ?? document.body;
    expect(screen.getByText(t('cv:status.conflict'))).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(t('cv:fields.headline'), { exact: false }), {
      target: { value: 'Mine again' },
    });
    await settle();
    expect(puts(calls)).toHaveLength(1);

    await userEvent
      .setup({ advanceTimers: vi.advanceTimersByTime })
      .click(within(alert as HTMLElement).getByRole('button', { name: t('cv:conflict.reload') }));
    await waitFor(() => {
      expect(screen.getByLabelText(t('cv:fields.headline'), { exact: false })).toHaveValue('Saved elsewhere');
    });
    expect(screen.queryByText(t('cv:conflict.title'))).not.toBeInTheDocument();
  });

  it('adds, reorders and removes items with the keyboard-reachable buttons', async () => {
    const calls = stubApi({
      'GET /api/v1/cv': () => json(mainCv({ revision: 1, is_sample: false, updated_at: '2026-11-28T08:00:00Z' })),
      'GET /api/v1/cv/preview': () => html('cv'),
      'PUT /api/v1/cv': () => json({ revision: 2, updated_at: '2026-11-28T09:00:00Z' }),
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage(<CvEditorPage />);
    await user.click(
      await screen.findByRole('button', {
        name: t('cv:sections.count', { section: t('cv:sections.skills'), count: 1 }),
      }),
    );
    await user.click(screen.getByRole('button', { name: t('cv:add.skills') }));
    const items = screen.getAllByRole('article', { name: /Backend|Untitled entry/ });
    expect(items).toHaveLength(2);
    const newSkill = screen.getAllByLabelText(t('cv:fields.skillName'), { exact: false })[1]!;
    fireEvent.change(newSkill, { target: { value: 'Cloud' } });
    await user.click(screen.getByRole('button', { name: t('cv:actions.moveItemUp', { item: 'Cloud' }) }));
    await settle();
    await waitFor(() => {
      expect(puts(calls)).toHaveLength(1);
    });
    const sent = puts(calls)[0]?.body as { document: { skills: { name: string; id: string }[] } };
    expect(sent.document.skills.map((s) => s.name)).toEqual(['Cloud', 'Backend']);
    expect(sent.document.skills[0]?.id).toMatch(/^[0-9a-f-]{36}$/);

    await user.click(screen.getByRole('button', { name: t('cv:actions.removeItem', { item: 'Backend' }) }));
    await settle();
    await waitFor(() => {
      expect(puts(calls)).toHaveLength(2);
    });
    expect((puts(calls)[1]?.body as { document: { skills: unknown[] } }).document.skills).toHaveLength(1);
  });
});
