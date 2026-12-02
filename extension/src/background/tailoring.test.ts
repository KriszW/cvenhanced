import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  apiError,
  BACKEND,
  fakeBackend,
  info,
  json,
  LISTING_ID,
  listingSummary,
  readyTailoring,
  savedListing,
  summaryOf,
  TAILORING_ID,
  tailoring,
  tailoringPage,
  TOKEN,
  type FakeBackend,
} from '../../test/backend';
import { contentSender, installFakeChrome, pageSender, type FakeChrome } from '../../test/chrome';
import type { ListingCapture } from '../shared/listing';
import type { ListingExtraction, RemoteListing, Reply } from '../shared/messages';
import { dispatch } from './handlers';
import { readJobs, resetPollerForTests } from './jobs';

const TAB = 7;
const PAGE = 'https://jobs.example/jobs/1';

const capture = (extra: Partial<ListingCapture> = {}): ListingCapture => ({
  url: PAGE,
  canonical_url: 'https://jobs.example/jobs/1?ref=canonical',
  source: 'generic',
  detection: 'json_ld',
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  description_text: 'Senior Go Engineer. Requirements: Go and PostgreSQL in production, Kubernetes, Rust.',
  requirements: ['Go and PostgreSQL in production', 'Kubernetes', 'Rust'],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [],
  language: 'en',
  confidence: 0.9,
  captured_at: '2026-11-28T10:00:00.000Z',
  ...extra,
});

let chrome: FakeChrome;
let backend: FakeBackend;

function page(type: string, payload: unknown) {
  return dispatch({ type, payload }, pageSender());
}

function data<T>(reply: Reply<unknown>): T {
  if (!reply.ok) throw new Error(`failed: ${reply.error.code} ${reply.error.statusName ?? ''}`);
  return reply.data as T;
}

async function withListing(c: ListingCapture = capture()): Promise<void> {
  await dispatch({ type: 'listing/report', payload: { capture: c } }, contentSender(PAGE, TAB));
}

async function pair(): Promise<void> {
  await chrome.storage.local.set({ backendUrl: BACKEND, token: TOKEN });
}

beforeEach(() => {
  chrome = installFakeChrome();
  backend = fakeBackend();
  vi.stubGlobal('fetch', backend.fetch);
  resetPollerForTests();
  backend.on('GET', '/api/v1/info', json(200, info(true)));
});

afterEach(() => {
  resetPollerForTests();
  vi.unstubAllGlobals();
});

describe('listing/lookup', () => {
  it('asks nothing while the extension is not paired', async () => {
    await withListing();
    expect(data<RemoteListing>(await page('listing/lookup', { tabId: TAB }))).toEqual({
      paired: false,
      backendUrl: 'http://localhost:8480',
      aiConfigured: null,
      listing: null,
      tailoring: null,
      matchPreview: null,
      matchPreviewError: null,
    });
    expect(backend.fetch).not.toHaveBeenCalled();
  });

  it('says whether AI is set up, also for a tab without a listing', async () => {
    await pair();
    const view = data<RemoteListing>(await page('listing/lookup', { tabId: 3 }));
    expect(view).toMatchObject({ paired: true, backendUrl: BACKEND, aiConfigured: true, listing: null });
    expect(backend.calls.map((c) => c.path)).toEqual(['/api/v1/info']);
  });

  it('looks the page up by its address and canonical address', async () => {
    await pair();
    await withListing();
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, {}));
    expect(data<RemoteListing>(await page('listing/lookup', { tabId: TAB })).listing).toBeNull();
    const [lookup] = backend.calledWith('GET', '/api/v1/jobs/listings/lookup');
    expect(lookup?.url.searchParams.get('url')).toBe(PAGE);
    expect(lookup?.url.searchParams.get('canonical_url')).toBe('https://jobs.example/jobs/1?ref=canonical');
    expect(lookup?.authorization).toBe(`Bearer ${TOKEN}`);
  });

  it('shows an applied listing with its ready tailoring: score, coverage, honesty, preview', async () => {
    await pair();
    await withListing();
    const ready = readyTailoring();
    backend
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary({ status: 'applied', applied_at: '2026-11-27T09:00:00Z', status_origin: 'extension_auto' }) }))
      .on('GET', '/api/v1/tailorings', json(200, tailoringPage([summaryOf(ready)])))
      .on('GET', '/api/v1/tailorings/{id}', json(200, ready));

    const view = data<RemoteListing>(await page('listing/lookup', { tabId: TAB }));
    // Who set the status comes with it: the panel says "added automatically" (A-09).
    expect(view.listing).toEqual({ id: LISTING_ID, status: 'applied', appliedAt: '2026-11-27T09:00:00Z', statusOrigin: 'extension_auto' });
    expect(view.tailoring).toEqual({
      id: TAILORING_ID,
      listingId: LISTING_ID,
      status: 'ready',
      errorCode: null,
      language: 'en',
      templateId: 'ats_classic',
      targetPages: null,
      pageCount: null,
      coverLetter: null,
      webUrl: `${BACKEND}/tailoring?id=${TAILORING_ID}`,
      result: {
        score: 75,
        matchedKeywords: ['Go', 'PostgreSQL', 'Kubernetes'],
        missingKeywords: ['Rust'],
        requirements: [
          { requirement: 'Go and PostgreSQL in production', covered: true },
          { requirement: 'Kubernetes', covered: true },
          { requirement: 'Rust', covered: false },
        ],
        notes: ['Lead with the payments work.'],
        revertedChanges: 3,
        headline: 'Backend engineer for payment services',
        summary: 'Backend engineer with nine years of payment services in Go and PostgreSQL.',
        highlights: ['Led the move to an event-driven design.', 'Mentored four engineers.', 'Built the route planning service.'],
      },
    });
    expect(backend.calledWith('GET', '/api/v1/tailorings')[0]?.url.searchParams.get('listing_id')).toBe(LISTING_ID);
    expect(backend.calledWith('GET', '/api/v1/tailorings')[0]?.url.searchParams.get('limit')).toBe('1');
    expect(view.matchPreview).toBeNull();
    expect(backend.calls.every((c) => c.authorization === `Bearer ${TOKEN}`)).toBe(true);
  });

  it('follows a tailoring that is still running, also one started in the web app', async () => {
    await pair();
    await withListing();
    backend
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }))
      .on('GET', '/api/v1/tailorings', json(200, tailoringPage([summaryOf(tailoring({ status: 'running' }))])));
    const view = data<RemoteListing>(await page('listing/lookup', { tabId: TAB }));
    expect(view.tailoring).toMatchObject({ status: 'running', result: null });
    expect(await readJobs()).toMatchObject({
      [`cv:${TAILORING_ID}`]: { tailoringId: TAILORING_ID, listingId: LISTING_ID, target: 'cv', title: 'Senior Go Engineer', company: 'Example Systems Kft.' },
    });
  });

  it('without AI, shows the keyword match of a saved listing, or why it cannot', async () => {
    await pair();
    await withListing();
    backend
      .on('GET', '/api/v1/info', json(200, info(false)))
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }))
      .on('GET', '/api/v1/tailorings', json(200, tailoringPage([])))
      .once('GET', '/api/v1/tailorings/match-preview', json(200, { listing_id: LISTING_ID, score: 67, keywords: ['Go', 'PostgreSQL', 'Rust'], matched_keywords: ['Go', 'PostgreSQL'], missing_keywords: ['Rust'] }))
      .once('GET', '/api/v1/tailorings/match-preview', apiError(422, 'TAILORING_MAIN_CV_MISSING'));

    const first = data<RemoteListing>(await page('listing/lookup', { tabId: TAB }));
    expect(first).toMatchObject({ aiConfigured: false, matchPreview: { score: 67, matchedKeywords: ['Go', 'PostgreSQL'], missingKeywords: ['Rust'] } });
    const second = data<RemoteListing>(await page('listing/lookup', { tabId: TAB }));
    expect(second).toMatchObject({ matchPreview: null, matchPreviewError: 'TAILORING_MAIN_CV_MISSING' });
    // GET /api/v1/info is reused for a minute.
    expect(backend.calledWith('GET', '/api/v1/info')).toHaveLength(1);
  });

  it('reports a backend that is down, refuses the token or answers something else', async () => {
    await pair();
    await withListing();
    backend.fetch.mockRejectedValueOnce(new TypeError('Failed to fetch'));
    backend.on('GET', '/api/v1/jobs/listings/lookup', apiError(401, 'ACCESS_TOKEN_INVALID'));
    // info failed (null), then the lookup's 401.
    expect(await page('listing/lookup', { tabId: TAB })).toEqual({ ok: false, error: { code: 'api', statusName: 'ACCESS_TOKEN_INVALID' } });
    backend.on('GET', '/api/v1/jobs/listings/lookup', new Response('<html>Bad gateway</html>', { status: 502, headers: { 'Content-Type': 'text/html' } }));
    expect(await page('listing/lookup', { tabId: TAB })).toEqual({ ok: false, error: { code: 'api', statusName: 'HTTP_502' } });
    backend.fetch.mockRejectedValue(new DOMException('The operation timed out.', 'TimeoutError'));
    await chrome.storage.session.clear();
    await withListing();
    expect(await page('listing/lookup', { tabId: TAB })).toEqual({ ok: false, error: { code: 'network' } });
  });

  it('needs the host permission of the backend', async () => {
    await pair();
    chrome.permissions.contains.mockResolvedValue(false);
    expect(await page('listing/lookup', { tabId: TAB })).toEqual({ ok: false, error: { code: 'permission_missing' } });
    expect(backend.fetch).not.toHaveBeenCalled();
  });
});

describe('tailoring/start (the one click)', () => {
  beforeEach(async () => {
    await pair();
    backend
      .on('POST', '/api/v1/jobs/listings', json(201, savedListing()))
      .on('POST', '/api/v1/tailorings', json(202, tailoring()))
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }))
      .on('GET', '/api/v1/tailorings', json(200, tailoringPage([summaryOf(tailoring())])));
  });

  it('saves the listing with the user\'s edits, starts the tailoring and follows it', async () => {
    await withListing();
    await page('listing/update', { tabId: TAB, capture: capture({ title: 'Senior Go Engineer (edited)' }) });

    const view = data<RemoteListing>(await page('tailoring/start', { tabId: TAB, language: 'de', templateId: 'compact', targetPages: 2 }));

    const [saved] = backend.calledWith('POST', '/api/v1/jobs/listings');
    expect(saved?.body).toMatchObject({ url: PAGE, title: 'Senior Go Engineer (edited)', requirements: ['Go and PostgreSQL in production', 'Kubernetes', 'Rust'] });
    expect(backend.calledWith('POST', '/api/v1/tailorings')[0]?.body).toEqual({ listing_id: LISTING_ID, language: 'de', template_id: 'compact', target_pages: 2 });
    expect(view).toMatchObject({ listing: { id: LISTING_ID }, tailoring: { id: TAILORING_ID, status: 'pending' } });
    expect(await readJobs()).toMatchObject({
      [`cv:${TAILORING_ID}`]: { target: 'cv', backendUrl: BACKEND, title: 'Senior Go Engineer (edited)', status: 'pending', failures: 0 },
    });
    expect(chrome.alarms.all.has('cvenhanced-tailoring-poll')).toBe(true);
  });

  it('leaves the language, template and target length to the backend when null', async () => {
    await withListing();
    await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: null });
    expect(backend.calledWith('POST', '/api/v1/tailorings')[0]?.body).toEqual({ listing_id: LISTING_ID });
  });

  it('retries without target_pages on a backend from before target_pages existed', async () => {
    await withListing();
    backend
      .once('POST', '/api/v1/tailorings', apiError(400, 'VALIDATION_FAILED'))
      .on('POST', '/api/v1/tailorings', json(202, tailoring()));
    data(await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: 2 }));
    expect(backend.calledWith('POST', '/api/v1/tailorings').map((c) => c.body)).toEqual([
      { listing_id: LISTING_ID, target_pages: 2 },
      { listing_id: LISTING_ID },
    ]);
  });

  it('without AI, saves the listing and answers the keyword match instead', async () => {
    await withListing();
    backend
      .on('POST', '/api/v1/tailorings', apiError(503, 'AI_NOT_CONFIGURED'))
      .on('GET', '/api/v1/tailorings', json(200, tailoringPage([])))
      .on('GET', '/api/v1/tailorings/match-preview', json(200, { listing_id: LISTING_ID, score: 50, keywords: ['Go', 'Rust'], matched_keywords: ['Go'], missing_keywords: ['Rust'] }));
    const view = data<RemoteListing>(await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: 2 }));
    expect(view).toMatchObject({ aiConfigured: false, tailoring: null, matchPreview: { score: 50 } });
    expect(backend.calledWith('POST', '/api/v1/jobs/listings')).toHaveLength(1);
    expect(await readJobs()).toEqual({});
  });

  it('says why when the main CV is missing', async () => {
    await withListing();
    backend.on('POST', '/api/v1/tailorings', apiError(422, 'TAILORING_MAIN_CV_MISSING'));
    expect(await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: null })).toEqual({
      ok: false,
      error: { code: 'api', statusName: 'TAILORING_MAIN_CV_MISSING' },
    });
  });

  it('needs a listing in the tab and a paired extension', async () => {
    expect(await page('tailoring/start', { tabId: 4, language: null, templateId: null, targetPages: null })).toEqual({ ok: false, error: { code: 'no_listing' } });
    await chrome.storage.local.remove('token');
    await withListing();
    expect(await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: null })).toEqual({ ok: false, error: { code: 'not_paired' } });
  });

  it('refuses an unknown template, a malformed language, out-of-range targetPages or tailoring id', async () => {
    expect(await page('tailoring/start', { tabId: TAB, language: 'english please', templateId: null, targetPages: null })).toEqual({ ok: false, error: { code: 'invalid_message' } });
    expect(await page('tailoring/start', { tabId: TAB, language: null, templateId: 'fancy', targetPages: null })).toEqual({ ok: false, error: { code: 'invalid_message' } });
    expect(await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: 0 })).toEqual({ ok: false, error: { code: 'invalid_message' } });
    expect(await page('tailoring/retry', { tabId: TAB, tailoringId: '../../me' })).toEqual({ ok: false, error: { code: 'invalid_message' } });
  });

  it('retries a failed tailoring and follows it again', async () => {
    await withListing();
    backend.on('POST', '/api/v1/tailorings/{id}/retry', json(202, tailoring()));
    data(await page('tailoring/retry', { tabId: TAB, tailoringId: TAILORING_ID }));
    expect(backend.calledWith('POST', '/api/v1/tailorings/{id}/retry')[0]?.path).toBe(`/api/v1/tailorings/${TAILORING_ID}/retry`);
    expect(Object.keys(await readJobs())).toEqual([`cv:${TAILORING_ID}`]);
  });

  it('writes a cover letter and follows the letter', async () => {
    await withListing();
    const ready = readyTailoring();
    backend
      .on('POST', '/api/v1/tailorings/{id}/cover-letter', json(202, { status: 'pending', tone: 'formal', length: 'medium', language: 'en', revision: 0, created_at: ready.created_at, updated_at: ready.updated_at }))
      .on('GET', '/api/v1/tailorings/{id}', json(200, { ...ready, cover_letter: { status: 'pending', tone: 'formal', length: 'medium', language: 'en', revision: 0, created_at: ready.created_at, updated_at: ready.updated_at } }));
    data(await page('tailoring/coverLetter', { tabId: TAB, tailoringId: TAILORING_ID }));
    expect(backend.calledWith('POST', '/api/v1/tailorings/{id}/cover-letter')[0]?.body).toEqual({});
    expect(await readJobs()).toMatchObject({ [`cover_letter:${TAILORING_ID}`]: { target: 'cover_letter', status: 'pending' } });
  });

  it('never answers with the token', async () => {
    await withListing();
    const replies = [
      await page('tailoring/start', { tabId: TAB, language: null, templateId: null, targetPages: 2 }),
      await page('listing/lookup', { tabId: TAB }),
    ];
    for (const reply of replies) expect(JSON.stringify(reply)).not.toContain(TOKEN);
    expect(JSON.stringify(chrome.runtime.sendMessage.mock.calls)).not.toContain(TOKEN);
  });
});

describe('the tracker: save and mark as applied', () => {
  beforeEach(async () => {
    await pair();
    await withListing();
    backend.on('GET', '/api/v1/tailorings', json(200, tailoringPage([])));
  });

  it('saves the listing', async () => {
    backend.on('POST', '/api/v1/jobs/listings', json(201, savedListing())).on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    expect(data<RemoteListing>(await page('listing/save', { tabId: TAB })).listing).toEqual({ id: LISTING_ID, status: 'saved', appliedAt: null, statusOrigin: 'manual' });
    expect(backend.calledWith('POST', '/api/v1/jobs/listings')[0]?.body).toMatchObject({ url: PAGE, source: 'generic', captured_at: '2026-11-28T10:00:00.000Z' });
  });

  it('saves an unsaved listing first, then moves it to applied, as the owner\'s click in the extension', async () => {
    backend
      .once('GET', '/api/v1/jobs/listings/lookup', json(200, {}))
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary({ status: 'applied', applied_at: '2026-11-28T10:01:00Z', status_origin: 'extension_manual' }) }))
      .on('POST', '/api/v1/jobs/listings', json(201, savedListing()))
      .on('POST', '/api/v1/jobs/listings/{id}/status', new Response(null, { status: 204 }));
    const view = data<RemoteListing>(await page('listing/markApplied', { tabId: TAB }));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')[0]).toMatchObject({
      path: `/api/v1/jobs/listings/${LISTING_ID}/status`,
      body: { status: 'applied', restore: false, origin: 'extension_manual' },
    });
    expect(view.listing).toEqual({ id: LISTING_ID, status: 'applied', appliedAt: '2026-11-28T10:01:00Z', statusOrigin: 'extension_manual' });
  });

  it('marks as applied on a backend from before origins, without the origin', async () => {
    backend
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }))
      .once('POST', '/api/v1/jobs/listings/{id}/status', apiError(400, 'VALIDATION_FAILED'))
      .on('POST', '/api/v1/jobs/listings/{id}/status', new Response(null, { status: 204 }));
    data(await page('listing/markApplied', { tabId: TAB }));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status').map((c) => c.body)).toEqual([
      { status: 'applied', restore: false, origin: 'extension_manual' },
      { status: 'applied', restore: false },
    ]);
  });

  it('leaves an applied listing as it is, and explains an archived one', async () => {
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary({ status: 'applied', applied_at: '2026-11-20T10:00:00Z' }) }));
    data(await page('listing/markApplied', { tabId: TAB }));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(0);

    backend
      .on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary({ status: 'archived' }) }))
      .on('POST', '/api/v1/jobs/listings/{id}/status', apiError(409, 'LISTING_ARCHIVED'));
    expect(await page('listing/markApplied', { tabId: TAB })).toEqual({ ok: false, error: { code: 'api', statusName: 'LISTING_ARCHIVED' } });
  });
});

describe('listing/extract (Extract with AI)', () => {
  const pageText = { url: PAGE, title: 'Senior Go Engineer - Example Systems', text: 'Senior Go Engineer\nRequirements: Go', lang: 'en' };
  const extracted = { ...capture({ title: 'Senior Go Engineer', requirements: ['Go'] }), canonical_url: undefined };

  beforeEach(async () => {
    await pair();
  });

  it('sends the page text with what the detector found, and answers the AI\'s reading to check', async () => {
    await withListing();
    chrome.tabs.sendMessage.mockResolvedValue({ ok: true, data: pageText });
    backend.on('POST', '/api/v1/jobs/extract', json(200, { listing: extracted, dropped: { total: 2, requirements: 2, nice_to_have: 0, responsibilities: 0, benefits: 0, extra_info: 0, fields: ['salary_text'] } }));

    const result = data<ListingExtraction>(await page('listing/extract', { tabId: TAB }));

    expect(chrome.tabs.sendMessage).toHaveBeenCalledWith(TAB, { type: 'content/pageText', payload: {} }, { frameId: 0 });
    const [sent] = backend.calledWith('POST', '/api/v1/jobs/extract');
    expect(sent?.body).toMatchObject({ url: PAGE, page_title: pageText.title, page_text: pageText.text, html_lang: 'en', partial: { url: PAGE, title: 'Senior Go Engineer' } });
    expect(result).toEqual({ capture: expect.objectContaining({ url: PAGE, requirements: ['Go'] }) as unknown, dropped: 2, droppedFields: ['salary_text'] });
    // Nothing is stored: the user checks it first.
    expect(backend.calledWith('POST', '/api/v1/jobs/listings')).toHaveLength(0);
  });

  it('reads a page the detector found nothing on, injecting the reader when needed', async () => {
    chrome.tabs.sendMessage.mockRejectedValueOnce(new Error('Receiving end does not exist'));
    chrome.scripting.executeScript.mockResolvedValueOnce([] as never);
    chrome.tabs.sendMessage.mockResolvedValueOnce({ ok: true, data: { ...pageText, lang: 'not a tag!' } });
    backend.on('POST', '/api/v1/jobs/extract', json(200, { listing: extracted, dropped: { total: 0, requirements: 0, nice_to_have: 0, responsibilities: 0, benefits: 0, extra_info: 0, fields: [] } }));
    data(await page('listing/extract', { tabId: TAB }));
    const body = backend.calledWith('POST', '/api/v1/jobs/extract')[0]?.body as Record<string, unknown>;
    expect(body).not.toHaveProperty('partial');
    expect(body).not.toHaveProperty('html_lang');
  });

  it('explains an empty page, a page it cannot read, and a backend without AI', async () => {
    chrome.tabs.sendMessage.mockResolvedValueOnce({ ok: true, data: { ...pageText, text: '   ' } });
    expect(await page('listing/extract', { tabId: TAB })).toEqual({ ok: false, error: { code: 'page_empty' } });
    chrome.tabs.sendMessage.mockResolvedValueOnce({ ok: true, data: { ...pageText, url: 'chrome://settings' } });
    expect(await page('listing/extract', { tabId: TAB })).toEqual({ ok: false, error: { code: 'tab_unavailable' } });
    chrome.tabs.sendMessage.mockResolvedValueOnce({ ok: true, data: pageText });
    backend.on('POST', '/api/v1/jobs/extract', apiError(503, 'AI_NOT_CONFIGURED'));
    expect(await page('listing/extract', { tabId: TAB })).toEqual({ ok: false, error: { code: 'api', statusName: 'AI_NOT_CONFIGURED' } });
  });
});
