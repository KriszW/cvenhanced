import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiError, BACKEND, fakeBackend, json, LISTING_ID, listingSummary, TAILORING_ID, TOKEN, type FakeBackend, type Recorded } from '../../test/backend';
import { contentSender, installFakeChrome, pageSender, type FakeChrome } from '../../test/chrome';
import type { components } from '../shared/api/schema.gen';
import type { AutofillView, FieldFill, FilePayload, FrameScan, LearnItem } from '../shared/autofill';
import type { ListingCapture } from '../shared/listing';
import type { Reply } from '../shared/messages';
import { inheritListing, REMEMBER_MS } from './autofill';
import { dispatch } from './handlers';

type Schemas = components['schemas'];

const TAB = 7;
const PAGE = 'https://jobs.example/apply/1?token=secret#form';
const FRAME_URL = 'https://boards.example.com/embed/job';
const PDF = new TextEncoder().encode('%PDF-1.7 fictional CV');

interface FrameFake {
  scan: Partial<FrameScan> & { fields: FrameScan['fields'] };
  /** What the frame answers to collect. */
  items?: LearnItem[];
  attention?: number;
}

let chrome: FakeChrome;
let backend: FakeBackend;
let frames: Record<string, FrameFake>;
/** Every message the worker sent to a frame, by document. */
let sent: { documentId: string; type: string; payload: Record<string, unknown> }[];

function scanOf(url: string, fake: FrameFake): FrameScan {
  return { url, title: 'Apply', lang: 'en', referrer: '', kept: 0, truncated: 0, childFrames: [], ...fake.scan };
}

function installFrames(map: Record<string, { frameId: number; url: string; fake: FrameFake }>): void {
  frames = Object.fromEntries(Object.entries(map).map(([doc, f]) => [doc, f.fake]));
  chrome.scripting.executeScript.mockImplementation(() =>
    Promise.resolve(Object.entries(map).map(([documentId, f]) => ({ frameId: f.frameId, documentId, result: undefined }))),
  );
  let runId = '';
  chrome.tabs.sendMessage.mockImplementation((...args: unknown[]) => {
    const [, message, options] = args as [number, { type: string; payload: Record<string, unknown> }, { documentId?: string; frameId?: number }];
    const documentId = options.documentId ?? (options.frameId === 0 ? 'doc-top' : '');
    sent.push({ documentId, type: message.type, payload: message.payload });
    const frame = map[documentId];
    if (message.type === 'content/ping') return Promise.resolve({ ok: true, data: { url: PAGE } });
    if (frame === undefined) return Promise.reject(new Error('No frame'));
    const fills = (message.payload.fills ?? []) as FieldFill[];
    switch (message.type) {
      case 'autofill/scan':
        return Promise.resolve({ ok: true, data: scanOf(frame.url, frame.fake) });
      case 'autofill/apply':
        runId = message.payload.runId as string;
        return Promise.resolve({
          ok: true,
          data: {
            counts: {
              filled: fills.filter((f) => f.action !== 'skip' && !f.review).length,
              review: fills.filter((f) => f.action !== 'skip' && f.review).length,
              sensitive: fills.filter((f) => f.sensitive).length,
              missing: 0,
            },
            attention: frame.fake.attention ?? fills.filter((f) => f.review || f.sensitive).length,
          },
        });
      case 'autofill/ping':
        return Promise.resolve({ ok: true, data: { alive: message.payload.runId === runId } });
      case 'autofill/collect':
        return Promise.resolve({ ok: true, data: { items: frame.fake.items ?? [] } });
      case 'autofill/focus':
        return Promise.resolve({ ok: true, data: { found: true } });
      case 'autofill/undo':
        return Promise.resolve({ ok: true, data: { restored: 1 } });
      default:
        return Promise.resolve({ ok: true, data: { shown: true, cleared: true } });
    }
  });
}

function plan(fills: Schemas['Fill'][], extra: Partial<Schemas['FillPlan']> = {}): Schemas['FillPlan'] {
  return {
    id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e77',
    page_url: 'https://jobs.example/apply/1',
    page_title: 'Apply',
    fills,
    summary: { fields: fills.length, filled: 0, skipped: 0, sensitive: 0, needs_review: 0, by_source: { profile: 0, cv: 0, tailored_cv: 0, listing: 0, answer_library: 0, ai_draft: 0 } },
    ai_status: 'used',
    created_at: '2026-11-28T10:00:00Z',
    ...extra,
  };
}

const fill = (key: string, partial: Partial<Schemas['Fill']>): Schemas['Fill'] => ({
  key,
  action: 'set',
  source: 'profile',
  confidence: 0.95,
  needs_review: false,
  sensitive: false,
  ...partial,
});

function data<T>(reply: Reply<unknown>): T {
  if (!reply.ok) throw new Error(`failed: ${reply.error.code} ${reply.error.statusName ?? ''}`);
  return reply.data as T;
}

const page = (type: string, payload: unknown) => dispatch({ type, payload }, pageSender());
const toFrame = (documentId: string, type: string) => sent.filter((m) => m.documentId === documentId && m.type === type);

beforeEach(async () => {
  chrome = installFakeChrome();
  backend = fakeBackend();
  vi.stubGlobal('fetch', backend.fetch);
  vi.stubGlobal('crypto', { randomUUID: () => '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99' });
  sent = [];
  frames = {};
  await chrome.storage.local.set({ backendUrl: BACKEND, token: TOKEN });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

/** A page with a field, and another site's form in a frame (an upload and a sensitive question). */
function twoFrames(): void {
  installFrames({
    'doc-top': {
      frameId: 0,
      url: PAGE,
      fake: {
        scan: {
          fields: [{ key: 'k0', label: 'First name', type: 'text', required: true }],
          childFrames: ['https://boards.example.com', 'https://other.example.net'],
          referrer: '',
        },
      },
    },
    'doc-frame': {
      frameId: 5,
      url: FRAME_URL,
      fake: {
        scan: {
          fields: [
            { key: 'k0', label: 'Resume', type: 'file', required: true, accept: '.pdf' },
            { key: 'k1', label: 'Gender', type: 'select', required: false, options: [{ value: 'f', label: 'Female' }] },
          ],
        },
        items: [
          { question: 'Why us?', answer: 'Calm services.', field_type: 'textarea', was_ai_draft: true },
          { question: 'Gender', answer: 'Female', field_type: 'select', was_ai_draft: false },
        ],
      },
    },
  });
  backend.on(
    'POST',
    '/api/v1/autofill/plans',
    json(
      201,
      plan(
        [
          fill('f0.k0', { value: 'Jordan' }),
          fill('f1.k0', { action: 'attach_file', source: 'cv' }),
          // Even a backend that sent a value for a sensitive field: the frame never gets it.
          fill('f1.k1', { action: 'skip', source: 'none', sensitive: true, sensitive_category: 'gender', reason_code: 'SENSITIVE_QUESTION', value: 'Female' }),
        ],
        { file: { kind: 'main_cv', filename: 'Jordan Sample - CV.pdf' } },
      ),
    ),
  );
  backend.on('GET', '/api/v1/autofill/files/{kind}', new Response(PDF, { status: 200, headers: { 'Content-Type': 'application/pdf' } }));
}

describe('autofill/fill', () => {
  it('reads every frame it may reach, plans once, hands each frame its own fills and the CV to the frame that takes it', async () => {
    twoFrames();
    const view = data<AutofillView>(await page('autofill/fill', { tabId: TAB, overwrite: false }));

    expect(chrome.scripting.executeScript).toHaveBeenCalledWith({ target: { tabId: TAB, allFrames: true }, files: ['autofill.js'] });
    const [planCall] = backend.calledWith('POST', '/api/v1/autofill/plans');
    const body = planCall?.body as Schemas['CreateFillPlan'];
    expect(planCall?.authorization).toBe(`Bearer ${TOKEN}`);
    // Only the address's origin and path: a query or fragment may hold a token of the site.
    expect(body.page_url).toBe('https://jobs.example/apply/1');
    expect(body.fields.map((f) => f.key)).toEqual(['f0.k0', 'f1.k0', 'f1.k1']);
    expect(body.language).toBe('en');
    expect(body.listing_id).toBeUndefined();

    const [fileCall] = backend.calledWith('GET', '/api/v1/autofill/files/{kind}');
    expect(fileCall?.path).toBe('/api/v1/autofill/files/main_cv');
    expect(fileCall?.authorization).toBe(`Bearer ${TOKEN}`);

    const [topApply] = toFrame('doc-top', 'autofill/apply');
    expect(topApply?.payload.fills).toEqual([{ key: 'k0', action: 'set', value: 'Jordan', source: 'profile', review: false, sensitive: false }]);
    expect(topApply?.payload.files).toEqual([]);
    const [frameApply] = toFrame('doc-frame', 'autofill/apply');
    const frameFills = frameApply?.payload.fills as FieldFill[];
    expect(frameFills[0]).toMatchObject({ key: 'k0', action: 'attach_file', fileKind: 'cv' });
    expect(frameFills[1]).toEqual({ key: 'k1', action: 'skip', source: 'none', review: false, sensitive: true, reason: 'SENSITIVE_QUESTION' });
    const [file] = frameApply?.payload.files as FilePayload[];
    expect(file).toMatchObject({ kind: 'cv', name: 'Jordan Sample - CV.pdf', type: 'application/pdf' });
    expect(atob(file?.base64 ?? '')).toBe('%PDF-1.7 fictional CV');

    expect(view.run).toMatchObject({ counts: { filled: 2, review: 0, sensitive: 1, missing: 0 }, fileName: 'Jordan Sample - CV.pdf', fileError: null, fields: 3 });
    // The other site's frame the extension may not read: named, to ask the owner.
    expect(view.run?.unreachable).toEqual(['https://other.example.net/*']);
    // The bar shows on the page itself.
    expect(toFrame('doc-top', 'autofill/bar')[0]?.payload).toMatchObject({ counts: { filled: 2, sensitive: 1 }, language: 'en', note: null });
    expect(chrome.runtime.sendMessage).toHaveBeenCalledWith({ type: 'event/autofillChanged', payload: { tabId: TAB } });
    // Nothing the frames got holds the token.
    expect(JSON.stringify(sent)).not.toContain(TOKEN);
  });

  it('sends the fields of a scan with their current values only when the owner asked to overwrite', async () => {
    twoFrames();
    await page('autofill/fill', { tabId: TAB, overwrite: true });
    expect(toFrame('doc-top', 'autofill/scan')[0]?.payload).toEqual({ overwrite: true });
    expect(toFrame('doc-top', 'autofill/apply')[0]?.payload.overwrite).toBe(true);
  });

  it('asks for access when the page itself may not be read', async () => {
    chrome.scripting.executeScript.mockImplementation(() => Promise.reject(new Error('Cannot access contents of the page')));
    chrome.tabs.sendMessage.mockImplementation(() => Promise.resolve({ ok: true, data: { url: PAGE } }));
    const view = data<AutofillView>(await page('autofill/fill', { tabId: TAB, overwrite: false }));
    expect(view.blocked).toEqual(['https://jobs.example/*']);
    expect(view.run).toBeNull();
    expect(backend.calls).toEqual([]);
  });

  it('says so when no form field is found, and asks for a frame it may not read when that is all there is', async () => {
    installFrames({ 'doc-top': { frameId: 0, url: PAGE, fake: { scan: { fields: [] } } } });
    expect(await page('autofill/fill', { tabId: TAB, overwrite: false })).toEqual({ ok: false, error: { code: 'no_form' } });
    installFrames({ 'doc-top': { frameId: 0, url: PAGE, fake: { scan: { fields: [], childFrames: ['https://boards.example.com'] } } } });
    expect(data<AutofillView>(await page('autofill/fill', { tabId: TAB, overwrite: false })).blocked).toEqual(['https://boards.example.com/*']);
  });

  it('drops fields a frame describes outside the contract', async () => {
    installFrames({
      'doc-top': {
        frameId: 0,
        url: PAGE,
        fake: {
          scan: {
            fields: [
              { key: 'k0', label: 'x'.repeat(5000), type: 'text', required: true },
              { key: 'k1', label: 'Bad', type: 'password' as 'text', required: false },
            ],
          },
        },
      },
    });
    backend.on('POST', '/api/v1/autofill/plans', json(201, plan([fill('f0.k0', { value: 'Jordan' })])));
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    const body = backend.calledWith('POST', '/api/v1/autofill/plans')[0]?.body as Schemas['CreateFillPlan'];
    expect(body.fields.map((f) => [f.key, f.label.length])).toEqual([['f0.k0', 1000]]);
  });

  it('reports a CV the backend cannot give, and fills the rest', async () => {
    twoFrames();
    backend.on('GET', '/api/v1/autofill/files/{kind}', apiError(404, 'AUTOFILL_FILE_NOT_FOUND'));
    const view = data<AutofillView>(await page('autofill/fill', { tabId: TAB, overwrite: false }));
    expect(view.run).toMatchObject({ fileName: null, fileError: 'AUTOFILL_FILE_NOT_FOUND' });
    expect(toFrame('doc-frame', 'autofill/apply')[0]?.payload.files).toEqual([]);
  });

  it('attaches a cover letter where the plan names one (backends that plan it)', async () => {
    installFrames({ 'doc-top': { frameId: 0, url: PAGE, fake: { scan: { fields: [{ key: 'k0', label: 'Cover letter', type: 'file', required: false }] } } } });
    const letterFill = { ...fill('f0.k0', { action: 'attach_file', source: 'tailored_cv', needs_review: true }), file_kind: 'cover_letter' as const };
    const letterPlan = { ...plan([letterFill]), cover_letter_file: { tailoring_id: TAILORING_ID, filename: 'Jordan Sample - Example - Engineer - Cover letter.pdf' } };
    backend.on('POST', '/api/v1/autofill/plans', json(201, letterPlan));
    backend.on('GET', '/api/v1/autofill/files/{kind}', new Response(PDF, { status: 200, headers: { 'Content-Type': 'application/pdf' } }));
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    const [call] = backend.calledWith('GET', '/api/v1/autofill/files/{kind}');
    expect(call?.path).toBe('/api/v1/autofill/files/cover_letter');
    expect(call?.url.searchParams.get('tailoring_id')).toBe(TAILORING_ID);
    const [apply] = toFrame('doc-top', 'autofill/apply');
    expect((apply?.payload.fills as FieldFill[])[0]).toMatchObject({ fileKind: 'cover_letter', review: true });
    expect((apply?.payload.files as FilePayload[])[0]).toMatchObject({ kind: 'cover_letter', name: 'Jordan Sample - Example - Engineer - Cover letter.pdf' });
  });

  it('needs a token', async () => {
    await chrome.storage.local.remove('token');
    expect(await page('autofill/fill', { tabId: TAB, overwrite: false })).toEqual({ ok: false, error: { code: 'not_paired' } });
  });
});

describe('the listing a fill is for', () => {
  const capture: ListingCapture = {
    url: 'https://jobs.example/jobs/1',
    source: 'generic',
    detection: 'json_ld',
    title: 'Senior Go Engineer',
    company: 'Example Systems Kft.',
    description_text: 'Senior Go Engineer',
    requirements: [],
    nice_to_have: [],
    responsibilities: [],
    benefits: [],
    extra_info: [],
    confidence: 0.9,
    captured_at: '2026-11-28T10:00:00.000Z',
    apply_url: 'https://apply.example.org/jobs/1',
  };

  async function panelShowsSavedListing(): Promise<void> {
    await dispatch({ type: 'listing/report', payload: { capture } }, contentSender(capture.url, TAB));
    backend.on('GET', '/api/v1/info', json(200, { ai_configured: true }));
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    backend.on('GET', '/api/v1/tailorings', json(200, { items: [], next_cursor: null }));
    data(await page('listing/lookup', { tabId: TAB }));
  }

  function onePage(url: string, referrer = ''): void {
    installFrames({ 'doc-top': { frameId: 0, url, fake: { scan: { fields: [{ key: 'k0', label: 'Why us?', type: 'textarea', required: true }], referrer } } } });
    backend.on('POST', '/api/v1/autofill/plans', json(201, plan([fill('f0.k0', { value: 'Calm.', source: 'ai_draft', needs_review: true, confidence: 0.7 })])));
  }

  const planned = (): Recorded | undefined => backend.calledWith('POST', '/api/v1/autofill/plans').at(-1);

  it('is the listing the panel showed, on the application page of the same site or of its apply link', async () => {
    await panelShowsSavedListing();
    chrome.tabs.sendMessage.mockImplementation(() => Promise.resolve({ ok: true, data: { url: 'https://jobs.example/apply/1' } }));
    expect(data<AutofillView>(await page('autofill/status', { tabId: TAB })).listing).toEqual({ id: LISTING_ID, title: 'Senior Go Engineer', company: 'Example Systems Kft.' });

    onePage('https://jobs.example/apply/1');
    const view = data<AutofillView>(await page('autofill/fill', { tabId: TAB, overwrite: false }));
    expect((planned()?.body as Schemas['CreateFillPlan']).listing_id).toBe(LISTING_ID);
    expect(view.run?.listing?.id).toBe(LISTING_ID);
    expect(toFrame('doc-top', 'autofill/apply')[0]?.payload.fills).toEqual([
      { key: 'k0', action: 'set', value: 'Calm.', source: 'ai_draft', review: true, sensitive: false },
    ]);

    onePage('https://apply.example.org/jobs/1/form');
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    expect((planned()?.body as Schemas['CreateFillPlan']).listing_id).toBe(LISTING_ID);
  });

  it('is not used on another site, nor after two hours', async () => {
    await panelShowsSavedListing();
    onePage('https://elsewhere.example.net/apply');
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    expect((planned()?.body as Schemas['CreateFillPlan']).listing_id).toBeUndefined();

    const now = Date.now();
    vi.spyOn(Date, 'now').mockReturnValue(now + REMEMBER_MS + 1);
    onePage('https://jobs.example/apply/1');
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    expect((planned()?.body as Schemas['CreateFillPlan']).listing_id).toBeUndefined();
  });

  it('goes with a tab opened from the listing ("Apply" in a new tab), on any site', async () => {
    await panelShowsSavedListing();
    await inheritListing(8, TAB);
    onePage('https://elsewhere.example.net/apply');
    await page('autofill/fill', { tabId: 8, overwrite: false });
    expect((planned()?.body as Schemas['CreateFillPlan']).listing_id).toBe(LISTING_ID);
  });

  it('is found by the page the owner came from', async () => {
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    onePage('https://apply.example.org/form', 'https://jobs.example/jobs/1');
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    expect(backend.calledWith('GET', '/api/v1/jobs/listings/lookup')[0]?.url.searchParams.get('url')).toBe('https://jobs.example/jobs/1');
    expect((planned()?.body as Schemas['CreateFillPlan']).listing_id).toBe(LISTING_ID);
  });

  it('is dropped when the backend no longer has it, and the plan made without it', async () => {
    await panelShowsSavedListing();
    onePage('https://jobs.example/apply/1');
    backend.once('POST', '/api/v1/autofill/plans', apiError(404, 'LISTING_NOT_FOUND'));
    const view = data<AutofillView>(await page('autofill/fill', { tabId: TAB, overwrite: false }));
    const calls = backend.calledWith('POST', '/api/v1/autofill/plans');
    expect(calls.map((c) => (c.body as Schemas['CreateFillPlan']).listing_id)).toEqual([LISTING_ID, undefined]);
    expect(view.run?.listing).toBeNull();
  });
});

describe('after the fill', () => {
  const RUN = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99';

  it('walks "Next field to review" through the frames in page order, and starts again at the end', async () => {
    twoFrames();
    frames['doc-top']!.attention = 1;
    frames['doc-frame']!.attention = 2;
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    for (let i = 0; i < 4; i++) data(await page('autofill/next', { tabId: TAB }));
    expect(sent.filter((m) => m.type === 'autofill/focus').map((m) => [m.documentId, m.payload.index])).toEqual([
      ['doc-top', 0],
      ['doc-frame', 0],
      ['doc-frame', 1],
      ['doc-top', 0],
    ]);
  });

  it('undoes the fill in every frame and takes the bar away', async () => {
    twoFrames();
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    const view = data<AutofillView>(await page('autofill/undo', { tabId: TAB }));
    expect(toFrame('doc-top', 'autofill/undo')).toHaveLength(1);
    expect(toFrame('doc-frame', 'autofill/undo')).toHaveLength(1);
    expect(toFrame('doc-top', 'autofill/clear')).toHaveLength(1);
    expect(view.run).toMatchObject({ undone: true, counts: { filled: 0, review: 0, sensitive: 0, missing: 0 } });
    expect(await page('autofill/save', { tabId: TAB })).toEqual({ ok: false, error: { code: 'no_fill' } });
  });

  it('saves the answers of every frame to the library, never a sensitive one', async () => {
    twoFrames();
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    backend.on('POST', '/api/v1/autofill/answers/learn', json(200, { created: 1, updated: 0, unchanged: 0, dropped_sensitive: 0, dropped_profile: 0, dropped_empty: 0 }));
    const view = data<AutofillView>(await page('autofill/save', { tabId: TAB }));
    const body = backend.calledWith('POST', '/api/v1/autofill/answers/learn')[0]?.body as Schemas['LearnAnswers'];
    expect(body).toEqual({
      page_url: 'https://jobs.example/apply/1',
      language: 'en',
      items: [{ question: 'Why us?', answer: 'Calm services.', field_type: 'textarea', was_ai_draft: true }],
    });
    expect(view.run?.learned).toMatchObject({ created: 1 });
    expect(toFrame('doc-top', 'autofill/bar').at(-1)?.payload.note).toEqual({ kind: 'saved', created: 1, updated: 0, unchanged: 0, dropped: 0 });
  });

  it('follows the owner editing marked fields, from any frame of the run', async () => {
    twoFrames();
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    const frameSender = { ...contentSender(FRAME_URL, TAB, 'doc-frame'), frameId: 5 };
    const reply = await dispatch(
      { type: 'autofill/frameUpdate', payload: { runId: RUN, counts: { filled: 1, review: 0, sensitive: 1, missing: 0 }, attention: 1 } },
      frameSender,
    );
    expect(data(reply)).toEqual({ accepted: true });
    expect(data<AutofillView>(await page('autofill/status', { tabId: TAB })).run?.counts).toEqual({ filled: 2, review: 0, sensitive: 1, missing: 0 });
    // Not from a page, not for another run.
    expect(await dispatch({ type: 'autofill/frameUpdate', payload: { runId: RUN, counts: { filled: 9, review: 0, sensitive: 0, missing: 0 }, attention: 0 } }, pageSender())).toEqual({
      ok: false,
      error: { code: 'forbidden_sender' },
    });
    expect(data(await dispatch({ type: 'autofill/frameUpdate', payload: { runId: 'other', counts: { filled: 9, review: 0, sensitive: 0, missing: 0 }, attention: 0 } }, frameSender))).toEqual({
      accepted: false,
    });
  });

  it('takes the bar buttons from the page: close removes the marks in every frame', async () => {
    twoFrames();
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    const reply = await dispatch({ type: 'autofill/barAction', payload: { runId: RUN, action: 'close' } }, contentSender(PAGE, TAB, 'doc-top'));
    expect(data(reply)).toEqual({ done: true });
    expect(toFrame('doc-top', 'autofill/clear')).toHaveLength(1);
    expect(toFrame('doc-frame', 'autofill/clear')).toHaveLength(1);
    expect(sent.every((m) => m.documentId === 'doc-top' || m.documentId === 'doc-frame' || m.type === 'content/ping')).toBe(true);
  });

  it('forgets a fill when the page is gone', async () => {
    twoFrames();
    await page('autofill/fill', { tabId: TAB, overwrite: false });
    chrome.tabs.sendMessage.mockImplementation(() => Promise.reject(new Error('No frame')));
    expect(data<AutofillView>(await page('autofill/status', { tabId: TAB })).run).toBeNull();
  });
});
