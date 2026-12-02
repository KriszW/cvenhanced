import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { mainCv, sampleDocument } from '@/test/cv';
import { renderRoutes } from '@/test/render';
import ImportPage from './ImportPage';
import { flagTarget, flaggedItems, formatCvDate } from './model';

const t = i18next.t.bind(i18next);
const id = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000a1';

function draft(): Schemas['CvDocument'] {
  const doc = sampleDocument();
  doc.basics.name = 'Robin Example';
  doc.work = [
    { ...doc.work[0]!, id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000b1' },
    {
      id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000b2',
      company: 'Example Data GmbH',
      position: 'Data Engineer',
      start_date: '2019-01',
      end_date: '2021-02',
      highlights: ['Moved nightly batches to streaming.'],
      keywords: [],
    },
  ];
  return doc;
}

function cvImport(overrides: Partial<Schemas['CvImport']> = {}): Schemas['CvImport'] {
  return {
    id,
    format: 'pdf',
    file_name: 'Robin CV.pdf',
    file_size: 84_211,
    file_available: true,
    status: 'ready',
    text_stats: { characters: 4210, words: 612, lines: 88, pages: 2, truncated: false },
    draft: draft(),
    flags: [
      { code: 'organisation_not_found', action: 'dropped', path: '/work', value: 'Invented Holdings Ltd.' },
      { code: 'date_month_unverified', action: 'kept', path: '/work/1/start_date', value: '2019-01' },
    ],
    duplicates: ['0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000b1'],
    created_at: '2026-11-28T09:15:00Z',
    ...overrides,
  };
}

/** The file picker's input (Mantine's FileInput shows a button for it). */
function fileInput(): HTMLInputElement {
  const input = document.querySelector<HTMLInputElement>('input[type="file"]');
  if (!input) throw new Error('no file input');
  return input;
}

function renderImport(path = `/cv-import?import=${id}`) {
  return renderRoutes(
    [
      { path: '/cv-import', element: <ImportPage /> },
      { path: '/cv', element: <p>editor</p> },
    ],
    path,
  );
}

describe('the import review', () => {
  it('shows the notes, marks duplicates and flagged entries, and merges into the CV it showed', async () => {
    const calls = stubApi({
      'GET /api/v1/cv/imports/:id': () => json(cvImport()),
      'GET /api/v1/cv': () => json(mainCv({ revision: 3, is_sample: false, updated_at: '2026-11-28T09:00:00Z' })),
      'POST /api/v1/cv/imports/:id/apply': () => json({ revision: 4, updated_at: '2026-11-28T09:20:00Z', added: 1, skipped: 1 }),
    });
    const user = userEvent.setup();
    const { router } = renderImport();

    expect(await screen.findByRole('heading', { level: 1, name: t('cv-import:review.title') })).toBeInTheDocument();
    const notes = screen.getByRole('region', { name: t('cv-import:flags.title') });
    expect(within(notes).getByText(t('cv-import:flags.codes.organisation_not_found'))).toBeInTheDocument();
    expect(within(notes).getByText(/Invented Holdings Ltd\./)).toBeInTheDocument();
    expect(within(notes).getByText(t('cv-import:flags.codes.date_month_unverified'))).toBeInTheDocument();
    expect(screen.getByText(t('cv-import:review.statsPages', { pages: '2', words: '612' }))).toBeInTheDocument();

    // jsdom has no wide screen: the phone layout, imported and current CV as tabs.
    const imported = await screen.findByRole('tabpanel', { name: t('cv-import:review.draft') });
    expect(within(imported).getByText(t('cv-import:badges.duplicate'))).toBeInTheDocument();
    expect(within(imported).getByText(t('cv-import:badges.check'))).toBeInTheDocument();
    expect(screen.getByText(t('cv-import:review.duplicates', { count: 1 }))).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: t('cv-import:review.current') }));
    expect(screen.getByRole('tabpanel', { name: t('cv-import:review.current') })).toHaveTextContent('Jordan Sample');
    await user.click(screen.getByRole('tab', { name: t('cv-import:review.draft') }));

    // Merge is chosen for a saved CV; replacing hides the duplicate marks.
    expect(screen.getByRole('radio', { name: t('cv-import:review.merge') })).toBeChecked();
    await user.click(screen.getByRole('button', { name: t('cv-import:review.apply') }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/cv');
    });
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ mode: 'merge', revision: 3 });
  });

  it('replaces a CV that is still the sample, and reloads after a conflict', async () => {
    let revision = 0;
    const calls = stubApi({
      'GET /api/v1/cv/imports/:id': () => json(cvImport({ duplicates: [] })),
      'GET /api/v1/cv': () => json(mainCv({ revision })),
      'POST /api/v1/cv/imports/:id/apply': () => {
        revision = 1;
        return json({ status_code: 3001, status_name: 'CV_REVISION_CONFLICT', trace_id: 'tr', message: 'x', details: { current_revision: 1 } }, 409);
      },
    });
    const user = userEvent.setup();
    renderImport();
    expect(await screen.findByRole('radio', { name: t('cv-import:review.replace') })).toBeChecked();
    await user.click(screen.getByRole('tab', { name: t('cv-import:review.current') }));
    expect(screen.getByText(t('cv-import:review.currentSample'))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('cv-import:review.apply') }));
    expect(await screen.findByText(t('cv-import:review.conflict'))).toBeInTheDocument();
    await waitFor(() => {
      expect(calls.filter((c) => c.path === '/api/v1/cv')).toHaveLength(2);
    });
  });

  it('shows the reading state, a failure with its reason, and a retired import', async () => {
    let imp = cvImport({ status: 'pending', draft: undefined, flags: [], duplicates: [] });
    stubApi({ 'GET /api/v1/cv/imports/:id': () => json(imp), 'GET /api/v1/cv': () => json(mainCv()) });
    const first = renderImport();
    expect(await screen.findByText(t('cv-import:pending.title'))).toBeInTheDocument();
    first.unmount();

    imp = cvImport({ status: 'failed', draft: undefined, error: 'AI_KEY_REJECTED' });
    const second = renderImport();
    expect(await screen.findByText(t('errors:status.AI_KEY_REJECTED'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('cv-import:failed.again') })).toHaveAttribute('href', '/cv-import');
    second.unmount();

    imp = cvImport({ status: 'discarded', discarded_at: '2026-11-28T10:00:00Z', file_available: false });
    renderImport();
    expect(await screen.findByText(t('cv-import:review.fileDeleted'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('cv-import:closed.openEditor') })).toHaveAttribute('href', '/cv');
  });

  it('discards an import and goes back to the list', async () => {
    const calls = stubApi({
      'GET /api/v1/cv/imports/:id': () => json(cvImport()),
      'GET /api/v1/cv': () => json(mainCv()),
      'POST /api/v1/cv/imports/:id/discard': () => noContent(),
      'GET /api/v1/cv/imports': () => json({ items: [], next_cursor: null }),
    });
    const user = userEvent.setup();
    const { router } = renderImport();
    await user.click(await screen.findByRole('button', { name: t('cv-import:review.discard') }));
    await waitFor(() => {
      expect(router.state.location.search).toBe('');
    });
    expect(calls.some((c) => c.path === `/api/v1/cv/imports/${id}/discard`)).toBe(true);
  });

  it('names a profile import as such: no file, read by the extension', async () => {
    stubApi({
      'GET /api/v1/cv/imports/:id': () =>
        json(
          cvImport({
            format: 'linkedin_profile',
            file_name: 'www.linkedin.com/in/robin-example',
            file_size: 0,
            file_available: false,
            text_stats: undefined,
            flags: [{ code: 'level_mapped', action: 'kept', path: '/languages/0/fluency', value: 'Full professional proficiency → C1' }],
          }),
        ),
      'GET /api/v1/cv': () => json(mainCv()),
    });
    renderImport();
    expect(await screen.findByRole('heading', { level: 1, name: t('cv-import:review.title') })).toBeInTheDocument();
    expect(screen.getByTestId('import-source')).toHaveTextContent(t('cv-import:format.linkedin_profile'));
    expect(screen.getByText(t('cv-import:review.profileFile', { name: 'www.linkedin.com/in/robin-example' }))).toBeInTheDocument();
    expect(screen.queryByText(t('cv-import:review.fileDeleted'))).not.toBeInTheDocument();
    expect(screen.getByText(t('cv-import:flags.introProfile'))).toBeInTheDocument();
    expect(screen.queryByText(t('cv-import:flags.intro'))).not.toBeInTheDocument();
  });
});

describe('the upload page', () => {
  it('lists earlier imports and refuses a file over 10 MB before sending it', async () => {
    const calls = stubApi({
      'GET /api/v1/cv/imports': () =>
        json({ items: [{ id, format: 'json_resume', file_name: 'robin.json', status: 'applied', flags: 2, created_at: '2026-11-28T09:15:00Z' }], next_cursor: null }),
    });
    const user = userEvent.setup();
    renderImport('/cv-import');
    const list = await screen.findByRole('list', { name: t('cv-import:list.label') });
    expect(within(list).getByRole('link', { name: 'robin.json' })).toHaveAttribute('href', `/cv-import?import=${id}`);
    expect(within(list).getByText(t('cv-import:status.applied'))).toBeInTheDocument();
    expect(within(list).getByText(t('cv-import:list.flags', { count: 2 }))).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: t('cv-import:upload.submit') }));
    expect(screen.getByText(t('cv-import:upload.required'))).toBeInTheDocument();
    const big = new File(['x'], 'big.pdf', { type: 'application/pdf' });
    Object.defineProperty(big, 'size', { value: 10_000_001 });
    await user.upload(fileInput(), big);
    await user.click(screen.getByRole('button', { name: t('cv-import:upload.submit') }));
    expect(await screen.findByText(t('cv-import:upload.tooLarge'))).toBeInTheDocument();
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(0);
  });

  it('lists a profile import with its source', async () => {
    stubApi({
      'GET /api/v1/cv/imports': () =>
        json({
          items: [{ id, format: 'linkedin_profile', file_name: 'www.linkedin.com/in/robin-example', status: 'ready', flags: 0, created_at: '2026-11-28T09:15:00Z' }],
          next_cursor: null,
        }),
    });
    renderImport('/cv-import');
    const list = await screen.findByRole('list', { name: t('cv-import:list.label') });
    expect(within(list).getByRole('link', { name: 'www.linkedin.com/in/robin-example' })).toBeInTheDocument();
    expect(within(list).getByTestId('import-source')).toHaveTextContent(t('cv-import:format.linkedin_profile'));
    expect(within(list).getByText(/^Sent by the browser extension/)).toBeInTheDocument();
  });

  it('uploads a file as a form and opens its review', async () => {
    const created = cvImport({ status: 'pending', draft: undefined, flags: [], duplicates: [] });
    stubApi({
      'GET /api/v1/cv/imports': () => json({ items: [], next_cursor: null }),
      'GET /api/v1/cv/imports/:id': () => json(created),
      'GET /api/v1/cv': () => json(mainCv()),
    });
    const stubbed = globalThis.fetch;
    const sent: unknown[] = [];
    vi.stubGlobal('fetch', async (input: Request) => {
      if (input.method === 'POST' && new URL(input.url).pathname === '/api/v1/cv/imports') {
        sent.push(input.headers.get('Content-Type'));
        return json(created, 202);
      }
      return stubbed(input);
    });
    const user = userEvent.setup();
    const { router } = renderImport('/cv-import');
    await screen.findByRole('button', { name: t('cv-import:upload.submit') });
    await user.upload(fileInput(), new File(['%PDF-1.7'], 'cv.pdf', { type: 'application/pdf' }));
    await user.click(screen.getByRole('button', { name: t('cv-import:upload.submit') }));
    expect(await screen.findByText(t('cv-import:pending.title'))).toBeInTheDocument();
    expect(router.state.location.search).toBe(`?import=${id}`);
    expect(String(sent[0])).toMatch(/^multipart\/form-data/);
  });

  it('explains how to set AI up when a PDF cannot be read without it', async () => {
    stubApi({ 'GET /api/v1/cv/imports': () => json({ items: [], next_cursor: null }) });
    const stubbed = globalThis.fetch;
    vi.stubGlobal('fetch', async (input: Request) =>
      input.method === 'POST' ? apiError('AI_NOT_CONFIGURED', 1101, 503) : stubbed(input),
    );
    const user = userEvent.setup();
    renderImport('/cv-import');
    await screen.findByRole('button', { name: t('cv-import:upload.submit') });
    await user.upload(fileInput(), new File(['%PDF-1.7'], 'cv.pdf', { type: 'application/pdf' }));
    await user.click(screen.getByRole('button', { name: t('cv-import:upload.submit') }));
    expect(await screen.findByText(t('cv-import:ai.notConfiguredTitle'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: t('cv-import:ai.openAbout') })).toHaveAttribute('href', '/about');
    // The chosen file can be removed with a named button (axe: button-name).
    await user.click(screen.getByRole('button', { name: t('cv-import:upload.clear') }));
    expect(screen.queryByText('cv.pdf')).not.toBeInTheDocument();
  });
});

describe('the import model', () => {
  it('reads where a flag points', () => {
    expect(flagTarget('/work/1/start_date')).toEqual({ section: 'work', index: 1 });
    expect(flagTarget('/work')).toEqual({ section: 'work', index: null });
    expect(flagTarget('/basics/profiles/0/url')).toEqual({ section: 'basics', index: null });
    expect(flagTarget('/references')).toEqual({ section: 'references', index: null });
    expect(flagTarget('/somewhere/2')).toEqual({ section: 'custom', index: 2 });
  });

  it('finds the entries kept flags point into', () => {
    const got = flaggedItems(draft(), cvImport().flags);
    expect([...got.ids]).toEqual(['0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000b2']);
    expect(got.basics).toBe(false);
    expect(flaggedItems(draft(), [{ code: 'name_not_found', action: 'kept', path: '/basics/name', value: 'x' }]).basics).toBe(true);
  });

  it('formats CV dates as calendar values', () => {
    expect(formatCvDate('2021-03', 'en')).toBe('Mar 2021');
    expect(formatCvDate('2021-03-01', 'en')).toBe('Mar 1, 2021');
    expect(formatCvDate('2021-03', 'hu')).toBe('2021. márc.');
    expect(formatCvDate('', 'en')).toBe('');
  });
});
