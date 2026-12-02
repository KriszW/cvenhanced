import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { EXTENSION_ID, contentSender, installFakeChrome, pageSender, type FakeChrome } from '../../test/chrome';
import type { ListingCapture } from '../shared/listing';
import type { Reply } from '../shared/messages';
import { dispatch, verifyTab } from './handlers';

const TOKEN = `cve_${'Tk3nOnlyForTests_'.repeat(3).slice(0, 43)}`;
const BACKEND = 'http://localhost:8494';

const capture = (url = 'https://jobs.example/jobs/1', extra: Partial<ListingCapture> = {}): ListingCapture => ({
  url,
  source: 'generic',
  detection: 'json_ld',
  title: 'Welder',
  description_text: 'Text',
  requirements: ['Certificate'],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [],
  confidence: 0.9,
  captured_at: '2026-11-28T10:00:00.000Z',
  ...extra,
});

let chrome: FakeChrome;
let fetchMock: ReturnType<typeof vi.fn>;

function page(type: string, payload: unknown) {
  return dispatch({ type, payload }, pageSender());
}

function data<T>(reply: Reply<unknown>): T {
  if (!reply.ok) throw new Error(`failed: ${reply.error.code}`);
  return reply.data as T;
}

function respond(status: number, body: unknown) {
  fetchMock.mockResolvedValueOnce(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
}

beforeEach(() => {
  chrome = installFakeChrome();
  fetchMock = vi.fn();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('who may ask', () => {
  it('refuses other extensions, web pages and sub-frames', async () => {
    expect(await dispatch({ type: 'settings/get', payload: {} }, { ...pageSender(), id: 'other' })).toEqual({ ok: false, error: { code: 'forbidden_sender' } });
    expect(await dispatch({ type: 'settings/get', payload: {} }, { id: EXTENSION_ID, url: 'https://evil.example/' })).toEqual({
      ok: false,
      error: { code: 'forbidden_sender' },
    });
    expect(await dispatch({ type: 'listing/report', payload: { capture: capture() } }, { ...contentSender('https://jobs.example/jobs/1'), frameId: 2 })).toEqual({
      ok: false,
      error: { code: 'forbidden_sender' },
    });
  });

  it('lets a content script report listings but nothing else', async () => {
    const sender = contentSender('https://jobs.example/jobs/1');
    expect((await dispatch({ type: 'settings/get', payload: {} }, sender)).ok).toBe(false);
    expect((await dispatch({ type: 'connection/check', payload: { force: true } }, sender)).ok).toBe(false);
    expect((await dispatch({ type: 'listing/report', payload: { capture: capture() } }, sender)).ok).toBe(true);
  });

  it('does not let a page pretend to be a content script', async () => {
    expect(await page('listing/report', { capture: capture() })).toEqual({ ok: false, error: { code: 'forbidden_sender' } });
  });

  it('refuses malformed messages', async () => {
    expect(await page('settings/get', { extra: true })).toEqual({ ok: false, error: { code: 'invalid_message' } });
    expect(await page('token/read', {})).toEqual({ ok: false, error: { code: 'invalid_message' } });
  });
});

describe('settings and the token', () => {
  it('saves the backend address and the token, and never returns the token', async () => {
    const saved = data<{ backendUrl: string; paired: boolean }>(await page('settings/save', { backendUrl: `${BACKEND}/`, token: ` ${TOKEN} ` }));
    expect(saved).toEqual({ backendUrl: BACKEND, paired: true, language: null, colorScheme: 'system', autoApplied: true });
    expect(chrome.storage.local.dump()).toMatchObject({ backendUrl: BACKEND, token: TOKEN });

    respond(200, { id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41', display_name: 'Alex Example', locale: 'en', auth_method: 'token' });
    const replies = [
      await page('settings/get', {}),
      await page('connection/check', { force: true }),
      await page('listing/get', { tabId: 1 }),
      await page('settings/language', { language: 'hu' }),
      await page('settings/save', { backendUrl: BACKEND }),
      await page('settings/forgetToken', {}),
    ];
    for (const reply of replies) expect(JSON.stringify(reply)).not.toContain(TOKEN);
    // Nor any event broadcast to pages.
    expect(JSON.stringify(chrome.runtime.sendMessage.mock.calls)).not.toContain(TOKEN);
  });

  it('keeps the token in storage that content scripts cannot read', async () => {
    vi.resetModules();
    await import('./service-worker');
    expect(chrome.storage.local.setAccessLevel).toHaveBeenCalledWith({ accessLevel: 'TRUSTED_CONTEXTS' });
    expect(chrome.sidePanel.setPanelBehavior).toHaveBeenCalledWith({ openPanelOnActionClick: true });
  });

  it('drops the token when the backend address changes without a new token', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    const view = data<{ paired: boolean }>(await page('settings/save', { backendUrl: 'https://other.example' }));
    expect(view.paired).toBe(false);
    expect(chrome.storage.local.dump()).not.toHaveProperty('token');
  });

  it('keeps the token when only the same address is saved again', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    expect(data<{ paired: boolean }>(await page('settings/save', { backendUrl: `${BACKEND}/` })).paired).toBe(true);
  });

  it('refuses a bad address or a bad token', async () => {
    expect(await page('settings/save', { backendUrl: 'localhost:8480' })).toEqual({ ok: false, error: { code: 'invalid_backend_url' } });
    expect(await page('settings/save', { backendUrl: BACKEND, token: 'secret' })).toEqual({ ok: false, error: { code: 'invalid_token' } });
  });

  it('forgets the token', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    expect(data<{ paired: boolean }>(await page('settings/forgetToken', {})).paired).toBe(false);
    expect(chrome.storage.local.dump()).not.toHaveProperty('token');
  });

  it('stores the UI language (null follows the browser)', async () => {
    expect(data<{ language: string | null }>(await page('settings/language', { language: 'hu' })).language).toBe('hu');
    expect(data<{ language: string | null }>(await page('settings/language', { language: null })).language).toBeNull();
    expect(chrome.runtime.sendMessage).toHaveBeenCalledWith({ type: 'event/settingsChanged', payload: {} });
  });
});

describe('connection/check', () => {
  it('is not paired without a token', async () => {
    expect(data(await page('connection/check', { force: true }))).toEqual({ state: 'not_paired', backendUrl: 'http://localhost:8480' });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('asks GET /api/v1/me with the bearer token and no cookies', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    respond(200, { id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41', display_name: 'Alex Example', locale: 'en', auth_method: 'token' });
    expect(data(await page('connection/check', { force: true }))).toEqual({
      state: 'connected',
      backendUrl: BACKEND,
      displayName: 'Alex Example',
      authMethod: 'token',
    });
    const request = fetchMock.mock.calls[0]?.[0] as Request;
    expect(request.url).toBe(`${BACKEND}/api/v1/me`);
    expect(request.method).toBe('GET');
    expect(request.headers.get('Authorization')).toBe(`Bearer ${TOKEN}`);
    expect(request.credentials).toBe('omit');
  });

  it('reuses a fresh result unless forced', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    respond(200, { id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41', display_name: '', locale: 'hu', auth_method: 'token' });
    await page('connection/check', { force: false });
    await page('connection/check', { force: false });
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('reports a refused token by its status name', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    respond(401, { status_code: 2002, status_name: 'ACCESS_TOKEN_INVALID', trace_id: 't', message: 'The personal access token is not valid' });
    expect(data(await page('connection/check', { force: true }))).toEqual({ state: 'failed', backendUrl: BACKEND, error: 'api', statusName: 'ACCESS_TOKEN_INVALID' });
  });

  it('reports an answer that is not the API error shape by its HTTP status', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    fetchMock.mockResolvedValueOnce(new Response('<html>Bad gateway</html>', { status: 502, headers: { 'Content-Type': 'text/html' } }));
    expect(data(await page('connection/check', { force: true }))).toMatchObject({ state: 'failed', error: 'api', statusName: 'HTTP_502' });
  });

  it('reports an unreachable backend and a missing host permission', async () => {
    await page('settings/save', { backendUrl: BACKEND, token: TOKEN });
    fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'));
    expect(data(await page('connection/check', { force: true }))).toMatchObject({ state: 'failed', error: 'network' });
    chrome.permissions.contains.mockResolvedValueOnce(false);
    expect(data(await page('connection/check', { force: true }))).toMatchObject({ state: 'failed', error: 'permission_missing' });
    expect(chrome.permissions.contains).toHaveBeenLastCalledWith({ origins: [`${BACKEND}/*`] });
  });
});

describe('listings per tab', () => {
  const pageStillThere = () => chrome.tabs.sendMessage.mockResolvedValue({ ok: true, data: { url: 'https://jobs.example/jobs/1' } });

  it('stores a reported listing, sets the badge, and clears both when the page has none', async () => {
    pageStillThere();
    const sender = contentSender('https://jobs.example/jobs/1', 7);
    await dispatch({ type: 'listing/report', payload: { capture: capture() } }, sender);
    expect(chrome.action.badges.get(7)).toBe('JOB');
    expect(data<{ capture: ListingCapture | null }>(await page('listing/get', { tabId: 7 })).capture?.title).toBe('Welder');
    expect(chrome.runtime.sendMessage).toHaveBeenCalledWith({ type: 'event/listingChanged', payload: { tabId: 7 } });

    await dispatch({ type: 'listing/report', payload: { capture: null } }, sender);
    expect(chrome.action.badges.get(7)).toBe('');
    expect(data<{ capture: ListingCapture | null }>(await page('listing/get', { tabId: 7 })).capture).toBeNull();
  });

  it('sets no badge for a weak heuristic guess', async () => {
    const sender = contentSender('https://jobs.example/jobs/1', 8);
    await dispatch({ type: 'listing/report', payload: { capture: capture(undefined, { detection: 'heuristic', confidence: 0.3 }) } }, sender);
    expect(chrome.action.badges.get(8)).toBe('');
  });

  it('refuses a report about another site than the sender', async () => {
    const reply = await dispatch({ type: 'listing/report', payload: { capture: capture('https://other.example/x') } }, contentSender('https://jobs.example/jobs/1'));
    expect(reply).toEqual({ ok: false, error: { code: 'forbidden_sender' } });
  });

  it('keeps the user\'s edit against automatic reports of the same page', async () => {
    pageStillThere();
    const sender = contentSender('https://jobs.example/jobs/1', 9);
    await dispatch({ type: 'listing/report', payload: { capture: capture() } }, sender);
    await page('listing/update', { tabId: 9, capture: capture(undefined, { title: 'Senior Welder' }) });
    const reply = await dispatch({ type: 'listing/report', payload: { capture: capture() } }, sender);
    expect(data(reply)).toEqual({ stored: false });
    expect(data<{ capture: ListingCapture; edited: boolean }>(await page('listing/get', { tabId: 9 }))).toMatchObject({ edited: true, capture: { title: 'Senior Welder' } });
  });

  it('rescans through the content script, and injects it once when the tab has none', async () => {
    chrome.tabs.sendMessage.mockResolvedValueOnce({ ok: true, data: { capture: capture('https://jobs.example/jobs/2') } });
    const scanned = data<{ capture: ListingCapture }>(await page('listing/scan', { tabId: 3, mode: 'generic' }));
    expect(scanned.capture.url).toBe('https://jobs.example/jobs/2');
    expect(chrome.tabs.sendMessage).toHaveBeenCalledWith(3, { type: 'content/scan', payload: { mode: 'generic' } }, { frameId: 0 });

    chrome.tabs.sendMessage.mockRejectedValueOnce(new Error('Receiving end does not exist'));
    chrome.scripting.executeScript.mockResolvedValueOnce([] as never);
    chrome.tabs.sendMessage.mockResolvedValueOnce({ ok: true, data: { capture: null } });
    expect(data<{ capture: null }>(await page('listing/scan', { tabId: 3, mode: 'auto' })).capture).toBeNull();
    expect(chrome.scripting.executeScript).toHaveBeenCalledWith({ target: { tabId: 3, frameIds: [0] }, files: ['content.js'] });
  });

  it('says so when a tab cannot be read at all', async () => {
    expect(await page('listing/scan', { tabId: 4, mode: 'generic' })).toEqual({ ok: false, error: { code: 'tab_unavailable' } });
  });

  it('drops a listing whose document is gone', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: capture() } }, contentSender('https://jobs.example/jobs/1', 11, 'doc-old'));
    chrome.tabs.sendMessage.mockRejectedValueOnce(new Error('No document with id doc-old'));
    await verifyTab(11);
    expect(chrome.tabs.sendMessage).toHaveBeenLastCalledWith(11, { type: 'content/ping', payload: {} }, { documentId: 'doc-old' });
    expect(chrome.action.badges.get(11)).toBe('');
    expect(data<{ capture: null }>(await page('listing/get', { tabId: 11 })).capture).toBeNull();
  });

  it('keeps a listing whose document still answers', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: capture() } }, contentSender('https://jobs.example/jobs/1', 12, 'doc-1'));
    chrome.tabs.sendMessage.mockResolvedValue({ ok: true, data: { url: 'https://jobs.example/jobs/1' } });
    await verifyTab(12);
    expect(data<{ capture: ListingCapture | null }>(await page('listing/get', { tabId: 12 })).capture?.title).toBe('Welder');
  });
});
