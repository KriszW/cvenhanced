import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiError, BACKEND, fakeBackend, json, LISTING_ID, listingSummary, savedListing, TOKEN, type FakeBackend } from '../../test/backend';
import { contentSender, installFakeChrome, pageSender, type FakeChrome } from '../../test/chrome';
import type { components } from '../shared/api/schema.gen';
import type { FrameScan } from '../shared/autofill';
import type { ListingCapture } from '../shared/listing';
import type { Reply, SentView } from '../shared/messages';
import { dispatch } from './handlers';
import { inheritSent, isSentNotification, onSentNotificationButton, onSentNotificationClicked, resetSentForTests, sentTabLoaded } from './sent';
import { REPEAT_MS } from './sentMachine';

type Schemas = components['schemas'];

const TAB = 7;
const RUN = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99';
const JOB_URL = 'https://jobs.example/jobs/1';
const APPLY_URL = 'https://jobs.example/apply/1';
const THANKS_URL = 'https://jobs.example/apply/1/thanks';

const CAPTURE: ListingCapture = {
  url: JOB_URL,
  source: 'generic',
  detection: 'json_ld',
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  description_text: 'Senior Go Engineer in Budapest.',
  requirements: ['Go', 'PostgreSQL'],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [],
  confidence: 0.9,
  captured_at: '2026-11-28T10:00:00.000Z',
  apply_url: 'https://apply.example.org/jobs/1',
};

let chrome: FakeChrome;
let backend: FakeBackend;

function data<T>(reply: Reply<unknown>): T {
  if (!reply.ok) throw new Error(`failed: ${reply.error.code} ${reply.error.statusName ?? ''}`);
  return reply.data as T;
}

const page = (type: string, payload: unknown) => dispatch({ type, payload }, pageSender());

function installAutofillFrame(url: string, title = 'Apply — Senior Go Engineer'): void {
  chrome.scripting.executeScript.mockImplementation(() => Promise.resolve([{ frameId: 0, documentId: 'doc-top', result: undefined }]));
  chrome.tabs.sendMessage.mockImplementation((...args: unknown[]) => {
    const [, message] = args as [number, { type: string }];
    if (message.type === 'content/ping') return Promise.resolve({ ok: true, data: { url } });
    if (message.type === 'autofill/scan') {
      const scan: FrameScan = { url, title, lang: 'en', referrer: '', kept: 0, truncated: 0, childFrames: [], fields: [{ key: 'k0', label: 'Email', type: 'email', required: true }] };
      return Promise.resolve({ ok: true, data: scan });
    }
    if (message.type === 'autofill/apply') {
      return Promise.resolve({ ok: true, data: { counts: { filled: 1, review: 0, sensitive: 0, missing: 0 }, attention: 0 } });
    }
    if (message.type === 'autofill/ping') return Promise.resolve({ ok: true, data: { alive: true } });
    if (message.type === 'autofill/undo') return Promise.resolve({ ok: true, data: { restored: 1 } });
    return Promise.resolve({ ok: true, data: { shown: true, cleared: true } });
  });
  backend.on(
    'POST',
    '/api/v1/autofill/plans',
    json(201, {
      id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e77',
      page_url: url,
      page_title: title,
      fills: [{ key: 'f0.k0', action: 'set', source: 'profile', value: 'jordan@example.com', confidence: 0.95, needs_review: false, sensitive: false }],
      summary: { fields: 1, filled: 1, skipped: 0, sensitive: 0, needs_review: 0, by_source: { profile: 1, cv: 0, tailored_cv: 0, listing: 0, answer_library: 0, ai_draft: 0 } },
      ai_status: 'used',
      created_at: '2026-11-28T10:00:00Z',
    }),
  );
}

beforeEach(async () => {
  resetSentForTests();
  chrome = installFakeChrome();
  backend = fakeBackend();
  vi.stubGlobal('fetch', backend.fetch);
  vi.stubGlobal('crypto', { randomUUID: () => RUN });
  await chrome.storage.local.set({ backendUrl: BACKEND, token: TOKEN });
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('strong signal from autofill', () => {
  it('saves an unsaved listing, marks it applied with origin extension_auto, notifies, and supports Undo', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: CAPTURE } }, contentSender(JOB_URL, TAB, 'doc-top'));
    installAutofillFrame(JOB_URL);
    data(await page('autofill/fill', { tabId: TAB, overwrite: false }));

    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, {}));
    backend.on('POST', '/api/v1/jobs/listings', json(201, savedListing()));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', new Response(null, { status: 204 }));

    const reply = await dispatch(
      { type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 4, cvAttached: true } },
      contentSender(JOB_URL, TAB, 'doc-top'),
    );
    expect(data(reply)).toEqual({ accepted: true });

    expect(backend.calledWith('POST', '/api/v1/jobs/listings')).toHaveLength(1);
    const [statusCall] = backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status');
    expect(statusCall?.path).toBe(`/api/v1/jobs/listings/${LISTING_ID}/status`);
    expect(statusCall?.authorization).toBe(`Bearer ${TOKEN}`);
    expect(statusCall?.body).toMatchObject({ status: 'applied', origin: 'extension_auto' });
    expect((statusCall?.body as Schemas['ChangeListingStatus']).at).toMatch(/^\d{4}-\d{2}-\d{2}T/);

    expect(chrome.notifications.create).toHaveBeenCalledTimes(1);
    const [notifId, notifOptions] = chrome.notifications.create.mock.calls[0] as [string, chrome.notifications.NotificationCreateOptions];
    expect(isSentNotification(notifId)).toBe(true);
    expect(notifOptions.title).toContain('Senior Go Engineer');
    expect(notifOptions.buttons?.map((b) => b.title)).toEqual(['Undo', 'Open tracker']);

    const view = data<SentView>(await page('sent/status', { tabId: TAB }));
    expect(view.outcome).toMatchObject({
      kind: 'marked',
      listingId: LISTING_ID,
      title: 'Senior Go Engineer',
      company: 'Example Systems Kft.',
      auto: true,
      minimal: false,
      undone: false,
      trackerUrl: `${BACKEND}/jobs?listing=${LISTING_ID}`,
    });

    // Undo through the notification button restores status 'saved' with origin extension_manual.
    await onSentNotificationButton(notifId, 0);
    const statusCalls = backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status');
    expect(statusCalls).toHaveLength(2);
    expect(statusCalls[1]?.body).toEqual({ status: 'saved', restore: false, origin: 'extension_manual' });
    expect(chrome.notifications.clear).toHaveBeenCalledWith(notifId);
    expect(data<SentView>(await page('sent/status', { tabId: TAB })).outcome).toMatchObject({ kind: 'marked', undone: true });

    // A second signal for the same listing within 24 h does nothing (even after Undo).
    await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 4, cvAttached: true } }, contentSender(JOB_URL, TAB, 'doc-top'));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(2);
  });

  it('falls back to a minimal capture when no listing is known for the filled page', async () => {
    installAutofillFrame('https://ats.example/apply/backend-role', 'Apply for Backend Engineer');
    data(await page('autofill/fill', { tabId: TAB, overwrite: false }));

    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, {}));
    backend.on('POST', '/api/v1/jobs/listings', json(201, savedListing({ title: 'Apply for Backend Engineer', company: '' })));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', new Response(null, { status: 204 }));

    await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 5, cvAttached: true } }, contentSender('https://ats.example/apply/backend-role', TAB, 'doc-top'));

    const [saveCall] = backend.calledWith('POST', '/api/v1/jobs/listings');
    expect(saveCall?.body).toMatchObject({ url: 'https://ats.example/apply/backend-role', title: 'Apply for Backend Engineer', confidence: 0, description_text: '' });
    expect(data<SentView>(await page('sent/status', { tabId: TAB })).outcome).toMatchObject({ kind: 'marked', minimal: true });
  });

  it('marks on click followed by page navigation, and rejects wrong runId, wrong frame or undone fill', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: CAPTURE } }, contentSender(JOB_URL, TAB, 'doc-top'));
    installAutofillFrame(JOB_URL);
    data(await page('autofill/fill', { tabId: TAB, overwrite: false }));

    expect(data(await dispatch({ type: 'sent/signal', payload: { runId: 'other', kind: 'submit', fieldCount: 1, cvAttached: false } }, contentSender(JOB_URL, TAB, 'doc-top')))).toEqual({
      accepted: false,
    });
    expect(data(await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 1, cvAttached: false } }, contentSender(JOB_URL, TAB, 'other-doc')))).toEqual({
      accepted: false,
    });
    expect(await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 1, cvAttached: false } }, pageSender())).toEqual({
      ok: false,
      error: { code: 'forbidden_sender' },
    });

    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', new Response(null, { status: 204 }));

    // Click alone waits; navigation completes it.
    await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'click', fieldCount: 4, cvAttached: true } }, contentSender(JOB_URL, TAB, 'doc-top'));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(0);

    chrome.tabs.sendMessage.mockImplementation((...args: unknown[]) => {
      const [, msg] = args as [number, { type: string }];
      if (msg.type === 'content/sentWatch') return Promise.resolve({ ok: true, data: { url: THANKS_URL, armed: true, confirmed: false } });
      if (msg.type === 'autofill/ping') return Promise.resolve({ ok: true, data: { alive: true } });
      if (msg.type === 'autofill/undo') return Promise.resolve({ ok: true, data: { restored: 1 } });
      return Promise.resolve({ ok: true, data: { shown: true, cleared: true } });
    });
    await sentTabLoaded(TAB);
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(1);

    // Undone autofill sessions ignore signals.
    data(await page('autofill/undo', { tabId: TAB }));
    expect(data(await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 1, cvAttached: false } }, contentSender(JOB_URL, TAB, 'doc-top')))).toEqual({
      accepted: false,
    });
  });

  it('leaves an already-applied listing alone and still works when notifications fail', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: CAPTURE } }, contentSender(JOB_URL, TAB, 'doc-top'));
    installAutofillFrame(JOB_URL);
    data(await page('autofill/fill', { tabId: TAB, overwrite: false }));

    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary({ status: 'applied' }) }));
    await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 4, cvAttached: true } }, contentSender(JOB_URL, TAB, 'doc-top'));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(0);
    expect(chrome.notifications.create).not.toHaveBeenCalled();

    // After REPEAT_MS with a fresh saved listing and notifications disabled, the panel still records the mark.
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + REPEAT_MS + 1000);
    chrome.notifications.create.mockRejectedValueOnce(new Error('notifications disabled'));
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary({ status: 'saved' }) }));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', json(200, { listing: savedListing({ status: 'applied' }).listing }));
    await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 4, cvAttached: true } }, contentSender(JOB_URL, TAB, 'doc-top'));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(1);
    expect(data<SentView>(await page('sent/status', { tabId: TAB })).outcome).toMatchObject({ kind: 'marked', auto: true });
  });
});

describe('medium + confirmation flow, settings and notifications', () => {
  it('suggests on medium submit, upgrades to applied on confirmation, and carries the listing across a new tab', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: CAPTURE } }, contentSender(JOB_URL, TAB, 'doc-top'));
    // "Apply" opened in a new tab (tab 9) on another host.
    await inheritSent(9, TAB);

    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', json(200, { listing: savedListing({ status: 'applied' }).listing }));

    const submitReply = await dispatch(
      { type: 'sent/submit', payload: { fieldCount: 5, cvAttached: true, referrer: '' } },
      contentSender('https://external-ats.example/apply', 9, 'doc-9'),
    );
    expect(data(submitReply)).toEqual({ accepted: true });
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(0);
    expect(data<SentView>(await page('sent/status', { tabId: 9 })).outcome).toMatchObject({ kind: 'suggested', title: 'Senior Go Engineer' });

    // Confirmation page loads: worker asks content script and marks applied.
    chrome.tabs.sendMessage.mockImplementation(() => Promise.resolve({ ok: true, data: { url: 'https://external-ats.example/thanks', armed: true, confirmed: true } }));
    await sentTabLoaded(9);
    const [statusCall] = backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status');
    expect(statusCall?.body).toMatchObject({ status: 'applied', origin: 'extension_auto' });
    expect(data<SentView>(await page('sent/status', { tabId: 9 })).outcome).toMatchObject({ kind: 'marked', auto: true });
  });

  it('finds a saved listing via referrer when the tab has no prior trail', async () => {
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    backend.on('GET', '/api/v1/jobs/listings/{id}', json(200, savedListing().listing));

    const reply = await dispatch(
      { type: 'sent/submit', payload: { fieldCount: 5, cvAttached: true, referrer: JOB_URL } },
      contentSender('https://other-ats.example/form', TAB, 'doc-top'),
    );
    expect(data(reply)).toEqual({ accepted: true });
    expect(data<SentView>(await page('sent/status', { tabId: TAB })).outcome).toMatchObject({ kind: 'suggested', title: 'Senior Go Engineer' });
  });

  it('only suggests when autoApplied is off, and marks manually when the owner accepts', async () => {
    data(await page('settings/autoApplied', { enabled: false }));
    await dispatch({ type: 'listing/report', payload: { capture: CAPTURE } }, contentSender(JOB_URL, TAB, 'doc-top'));
    installAutofillFrame(APPLY_URL);
    data(await page('autofill/fill', { tabId: TAB, overwrite: false }));

    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', json(200, { listing: savedListing({ status: 'applied' }).listing }));

    await dispatch({ type: 'sent/signal', payload: { runId: RUN, kind: 'submit', fieldCount: 4, cvAttached: true } }, contentSender(APPLY_URL, TAB, 'doc-top'));
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')).toHaveLength(0);
    expect(data<SentView>(await page('sent/status', { tabId: TAB }))).toMatchObject({
      autoApplied: false,
      outcome: { kind: 'suggested', title: 'Senior Go Engineer' },
    });

    const accepted = data<SentView>(await page('sent/accept', { tabId: TAB }));
    expect(accepted.outcome).toMatchObject({ kind: 'marked', auto: false, listingId: LISTING_ID });
    expect(backend.calledWith('POST', '/api/v1/jobs/listings/{id}/status')[0]?.body).toMatchObject({ status: 'applied', origin: 'extension_manual' });

    // Dismissing clears the panel notice.
    expect(data<SentView>(await page('sent/dismiss', { tabId: TAB })).outcome).toBeNull();
  });

  it('opens the tracker on notification click or second button, and does nothing when unpaired', async () => {
    await dispatch({ type: 'listing/report', payload: { capture: CAPTURE } }, contentSender(JOB_URL, TAB, 'doc-top'));
    backend.on('GET', '/api/v1/jobs/listings/lookup', json(200, { listing: listingSummary() }));
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', json(200, { listing: savedListing({ status: 'applied' }).listing }));

    await dispatch({ type: 'sent/confirmed', payload: {} }, contentSender(JOB_URL, TAB, 'doc-top'));
    const notifId = chrome.notifications.create.mock.calls[0]?.[0] ?? '';
    await onSentNotificationClicked(notifId);
    expect(chrome.tabs.create).toHaveBeenCalledWith({ url: `${BACKEND}/jobs?listing=${LISTING_ID}` });

    // Undo still tolerates a listing that was already deleted in the web app.
    backend.on('POST', '/api/v1/jobs/listings/{id}/status', apiError(404, 'LISTING_NOT_FOUND'));
    expect(data<SentView>(await page('sent/undo', { tabId: TAB })).outcome).toMatchObject({ kind: 'marked', undone: true });

    // Unpaired: no backend calls.
    await chrome.storage.local.remove('token');
    const before = backend.calls.length;
    await dispatch({ type: 'sent/confirmed', payload: {} }, contentSender(JOB_URL, 11, 'doc-11'));
    expect(backend.calls.length).toBe(before);
  });
});
