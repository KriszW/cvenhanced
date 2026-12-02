import { afterEach, describe, expect, it } from 'vitest';
import { EXTENSION_ID, EXTENSION_ORIGIN, contentSender, installFakeChrome, pageSender } from '../../test/chrome';
import {
  callWorker,
  ExtensionError,
  isFromWorker,
  isMessageOf,
  senderAllowed,
  senderKind,
  validateAutofillMessage,
  validateContentMessage,
  validatePageEvent,
  validateWorkerMessage,
  WORKER_REQUEST_SENDERS,
} from './messages';
import type { ListingCapture } from './listing';
import { vi } from 'vitest';

const capture: ListingCapture = {
  url: 'https://jobs.example/jobs/1',
  source: 'generic',
  detection: 'json_ld',
  description_text: 'Text',
  requirements: [],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [],
  confidence: 0.9,
  captured_at: '2026-11-28T10:00:00.000Z',
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('message validation', () => {
  it.each([
    { type: 'listing/report', payload: { capture } },
    { type: 'listing/report', payload: { capture: null } },
    { type: 'listing/get', payload: { tabId: 3 } },
    { type: 'listing/scan', payload: { tabId: 3, mode: 'generic' } },
    { type: 'listing/update', payload: { tabId: 3, capture } },
    { type: 'settings/get', payload: {} },
    { type: 'settings/save', payload: { backendUrl: 'http://localhost:8480' } },
    { type: 'settings/save', payload: { backendUrl: 'http://localhost:8480', token: 'cve_x' } },
    { type: 'settings/language', payload: { language: 'hu' } },
    { type: 'settings/language', payload: { language: null } },
    { type: 'settings/forgetToken', payload: {} },
    { type: 'connection/check', payload: { force: true } },
    { type: 'listing/lookup', payload: { tabId: 3 } },
    { type: 'listing/save', payload: { tabId: 3 } },
    { type: 'listing/markApplied', payload: { tabId: 3 } },
    { type: 'listing/extract', payload: { tabId: 3 } },
    { type: 'tailoring/start', payload: { tabId: 3, language: null, templateId: null, targetPages: null } },
    { type: 'tailoring/start', payload: { tabId: 3, language: 'pt-BR', templateId: 'modern_two_column', targetPages: 2 } },
    { type: 'tailoring/retry', payload: { tabId: 3, tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50' } },
    { type: 'tailoring/coverLetter', payload: { tabId: 3, tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50' } },
    { type: 'tailoring/download', payload: { tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50', document: 'cover_letter', format: 'docx' } },
    { type: 'settings/colorScheme', payload: { colorScheme: 'light' } },
    { type: 'settings/colorScheme', payload: { colorScheme: 'system' } },
    { type: 'profile/get', payload: { tabId: 3 } },
    { type: 'profile/read', payload: { tabId: 3 } },
    { type: 'profile/clear', payload: { tabId: 3 } },
    { type: 'profile/send', payload: { tabId: 3 } },
  ])('accepts $type', (message) => {
    expect(validateWorkerMessage(message)).toEqual(message);
  });

  it.each([
    ['an unknown type', { type: 'token/get', payload: {} }],
    ['a prototype key as type', { type: 'constructor', payload: {} }],
    ['an extra top-level key', { type: 'settings/get', payload: {}, extra: 1 }],
    ['an extra payload key', { type: 'settings/get', payload: { token: 'x' } }],
    ['a negative tab id', { type: 'listing/get', payload: { tabId: -1 } }],
    ['a fractional tab id', { type: 'listing/get', payload: { tabId: 1.5 } }],
    ['an unknown scan mode', { type: 'listing/scan', payload: { tabId: 1, mode: 'deep' } }],
    ['a bad capture', { type: 'listing/report', payload: { capture: { ...capture, url: 'javascript:1' } } }],
    ['an unknown language', { type: 'settings/language', payload: { language: 'de' } }],
    ['a payload that is not an object', { type: 'settings/get', payload: 'x' }],
    ['a string', 'settings/get'],
    ['null', null],
    ['a tailoring language that is not a tag', { type: 'tailoring/start', payload: { tabId: 1, language: 'en_GB!', templateId: null, targetPages: null } }],
    ['an unknown template', { type: 'tailoring/start', payload: { tabId: 1, language: null, templateId: 'fancy', targetPages: null } }],
    ['a missing template key', { type: 'tailoring/start', payload: { tabId: 1, language: null, targetPages: null } }],
    ['a missing targetPages key', { type: 'tailoring/start', payload: { tabId: 1, language: null, templateId: null } }],
    ['a targetPages outside 1..4', { type: 'tailoring/start', payload: { tabId: 1, language: null, templateId: null, targetPages: 5 } }],
    ['a fractional targetPages', { type: 'tailoring/start', payload: { tabId: 1, language: null, templateId: null, targetPages: 1.5 } }],
    ['a tailoring id that is not one', { type: 'tailoring/retry', payload: { tabId: 1, tailoringId: '../x' } }],
    ['an unknown export format', { type: 'tailoring/download', payload: { tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50', document: 'cv', format: 'odt' } }],
    ['an unknown export document', { type: 'tailoring/download', payload: { tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50', document: 'photo', format: 'pdf' } }],
    ['a download with a tab id', { type: 'tailoring/download', payload: { tabId: 1, tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50', document: 'cv', format: 'pdf' } }],
    ['an unknown colour scheme', { type: 'settings/colorScheme', payload: { colorScheme: 'sepia' } }],
    ['a profile read with a capture of the page', { type: 'profile/read', payload: { tabId: 1, capture: {} } }],
    ['a profile send without a tab', { type: 'profile/send', payload: {} }],
  ])('refuses %s', (_name, message) => {
    expect(validateWorkerMessage(message)).toBeNull();
  });

  it('validates content requests and page events by their own tables', () => {
    expect(validateContentMessage({ type: 'content/scan', payload: { mode: 'auto' } })).not.toBeNull();
    expect(validateContentMessage({ type: 'content/ping', payload: {} })).not.toBeNull();
    expect(validateContentMessage({ type: 'content/pageText', payload: {} })).not.toBeNull();
    expect(validateContentMessage({ type: 'content/pageText', payload: { max: 1 } })).toBeNull();
    expect(validateContentMessage({ type: 'content/profilePage', payload: {} })).not.toBeNull();
    expect(validateContentMessage({ type: 'content/readProfile', payload: {} })).not.toBeNull();
    expect(validateContentMessage({ type: 'content/readProfile', payload: { section: 'experience' } })).toBeNull();
    expect(validateContentMessage({ type: 'listing/get', payload: { tabId: 1 } })).toBeNull();
    expect(validatePageEvent({ type: 'event/listingChanged', payload: { tabId: 4 } })).not.toBeNull();
    expect(validatePageEvent({ type: 'event/profileChanged', payload: { tabId: 4 } })).not.toBeNull();
    expect(validatePageEvent({ type: 'event/profileChanged', payload: { tabId: 'x' } })).toBeNull();
    expect(validatePageEvent({ type: 'event/settingsChanged', payload: {} })).not.toBeNull();
    const ids = { listingId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e42', tailoringId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50' };
    expect(validatePageEvent({ type: 'event/tailoringChanged', payload: ids })).not.toBeNull();
    expect(validatePageEvent({ type: 'event/tailoringChanged', payload: { ...ids, listingId: 'x' } })).toBeNull();
    expect(validatePageEvent({ type: 'settings/get', payload: {} })).toBeNull();
  });

  it('lets only content scripts report listings, only the autofill script report its frames, and only pages ask for everything else', () => {
    expect(WORKER_REQUEST_SENDERS['listing/report']).toBe('content');
    expect(WORKER_REQUEST_SENDERS['autofill/frameUpdate']).toBe('frame');
    expect(WORKER_REQUEST_SENDERS['autofill/barAction']).toBe('frame');
    // A sent application (A-09): the autofill script in any frame of its fill; the detector in the top frame only.
    expect(WORKER_REQUEST_SENDERS['sent/signal']).toBe('frame');
    expect(WORKER_REQUEST_SENDERS['sent/submit']).toBe('content');
    expect(WORKER_REQUEST_SENDERS['sent/confirmed']).toBe('content');
    const fromScripts = new Set(['listing/report', 'autofill/frameUpdate', 'autofill/barAction', 'sent/signal', 'sent/submit', 'sent/confirmed']);
    const pageOnly = Object.entries(WORKER_REQUEST_SENDERS).filter(([type]) => !fromScripts.has(type));
    expect(pageOnly.every(([, kind]) => kind === 'page')).toBe(true);
  });

  it('checks what the page scripts say about a sent application: counts and yes/no only', () => {
    const RUN_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99';
    expect(validateWorkerMessage({ type: 'sent/signal', payload: { runId: RUN_ID, kind: 'submit', fieldCount: 9, cvAttached: true } })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'sent/signal', payload: { runId: RUN_ID, kind: 'click', fieldCount: 0, cvAttached: false } })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'sent/signal', payload: { runId: RUN_ID, kind: 'sent', fieldCount: 9, cvAttached: true } })).toBeNull();
    expect(validateWorkerMessage({ type: 'sent/signal', payload: { runId: RUN_ID, kind: 'submit', fieldCount: 9, cvAttached: true, email: 'jordan@example.com' } })).toBeNull();
    expect(validateWorkerMessage({ type: 'sent/submit', payload: { fieldCount: 6, cvAttached: false, referrer: 'https://jobs.example.com/jobs/1' } })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'sent/submit', payload: { fieldCount: 6, cvAttached: false, referrer: '' } })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'sent/submit', payload: { fieldCount: 6, cvAttached: false, referrer: 'javascript:alert(1)' } })).toBeNull();
    expect(validateWorkerMessage({ type: 'sent/submit', payload: { fieldCount: -1, cvAttached: false, referrer: '' } })).toBeNull();
    expect(validateWorkerMessage({ type: 'sent/confirmed', payload: {} })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'sent/confirmed', payload: { text: 'Thank you for applying' } })).toBeNull();
    for (const type of ['sent/status', 'sent/undo', 'sent/accept', 'sent/dismiss']) expect(validateWorkerMessage({ type, payload: { tabId: 3 } })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'settings/autoApplied', payload: { enabled: false } })).not.toBeNull();
    expect(validateWorkerMessage({ type: 'settings/autoApplied', payload: { enabled: 'no' } })).toBeNull();
    expect(validateContentMessage({ type: 'content/sentWatch', payload: { confirm: true } })).not.toBeNull();
    expect(validateContentMessage({ type: 'content/sentWatch', payload: {} })).toBeNull();
    expect(validatePageEvent({ type: 'event/sentChanged', payload: { tabId: 4 } })).not.toBeNull();
  });

  it('lets a frame request come from a sub-frame or the top frame, and a content request only from the top frame', () => {
    expect(senderAllowed('frame', 'frame')).toBe(true);
    expect(senderAllowed('frame', 'content')).toBe(true);
    expect(senderAllowed('frame', 'page')).toBe(false);
    expect(senderAllowed('content', 'frame')).toBe(false);
    expect(senderAllowed('page', 'content')).toBe(false);
  });

  const RUN = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99';
  const counts = { filled: 3, review: 1, sensitive: 1, missing: 0 };

  it.each([
    { type: 'autofill/status', payload: { tabId: 3 } },
    { type: 'autofill/fill', payload: { tabId: 3, overwrite: false } },
    { type: 'autofill/undo', payload: { tabId: 3 } },
    { type: 'autofill/next', payload: { tabId: 3 } },
    { type: 'autofill/save', payload: { tabId: 3 } },
    { type: 'autofill/frameUpdate', payload: { runId: RUN, counts, attention: 2 } },
    { type: 'autofill/barAction', payload: { runId: RUN, action: 'save' } },
  ])('accepts $type', (message) => {
    expect(validateWorkerMessage(message)).toEqual(message);
  });

  it.each([
    ['fill without the overwrite choice', { type: 'autofill/fill', payload: { tabId: 3 } }],
    ['an unknown bar action', { type: 'autofill/barAction', payload: { runId: RUN, action: 'submit' } }],
    ['a run id with odd characters', { type: 'autofill/barAction', payload: { runId: '../x', action: 'next' } }],
    ['counts with an extra key', { type: 'autofill/frameUpdate', payload: { runId: RUN, counts: { ...counts, kept: 1 }, attention: 0 } }],
    ['a negative count', { type: 'autofill/frameUpdate', payload: { runId: RUN, counts: { ...counts, filled: -1 }, attention: 0 } }],
  ])('refuses %s', (_name, message) => {
    expect(validateWorkerMessage(message)).toBeNull();
  });

  it('validates the autofill script requests by their own table', () => {
    const fill = { key: 'k1', action: 'set', value: 'Jordan', source: 'profile', review: false, sensitive: false };
    const file = { kind: 'cv', name: 'Jordan Sample - CV.pdf', type: 'application/pdf', base64: 'JVBERi0=' };
    expect(validateAutofillMessage({ type: 'autofill/scan', payload: { overwrite: true } })).not.toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/apply', payload: { runId: RUN, fills: [fill], files: [file], overwrite: false } })).not.toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/apply', payload: { runId: RUN, fills: [{ ...fill, action: 'submit' }], files: [], overwrite: false } })).toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/apply', payload: { runId: RUN, fills: [{ ...fill, extra: 1 }], files: [], overwrite: false } })).toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/apply', payload: { runId: RUN, fills: [], files: [{ ...file, url: 'https://x' }], overwrite: false } })).toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/focus', payload: { runId: RUN, index: 2 } })).not.toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/bar', payload: { runId: RUN, counts, language: 'hu', colorScheme: 'system', note: { kind: 'saved', created: 1, updated: 0, unchanged: 0, dropped: 1 } } })).not.toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/bar', payload: { runId: RUN, counts, language: 'hu', colorScheme: 'sepia', note: null } })).toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/bar', payload: { runId: RUN, counts, language: 'hu', note: null } })).toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/bar', payload: { runId: RUN, counts, language: 'de', colorScheme: 'dark', note: null } })).toBeNull();
    expect(validateAutofillMessage({ type: 'autofill/clear', payload: {} })).not.toBeNull();
    expect(validateAutofillMessage({ type: 'content/scan', payload: { mode: 'auto' } })).toBeNull();
    expect(validateContentMessage({ type: 'autofill/scan', payload: { overwrite: true } })).toBeNull();
    expect(validatePageEvent({ type: 'event/autofillChanged', payload: { tabId: 4 } })).not.toBeNull();
  });

  it('tells the detector and the autofill script their own message families apart', () => {
    expect(isMessageOf({ type: 'autofill/scan', payload: {} }, 'autofill/')).toBe(true);
    expect(isMessageOf({ type: 'autofill/scan', payload: {} }, 'content/')).toBe(false);
    expect(isMessageOf({ type: 'content/ping', payload: {} }, 'content/')).toBe(true);
    expect(isMessageOf('content/ping', 'content/')).toBe(false);
  });
});

describe('senderKind', () => {
  it('knows our pages, our worker and our content scripts in a top frame', () => {
    expect(senderKind(pageSender(), EXTENSION_ID, EXTENSION_ORIGIN)).toBe('page');
    expect(senderKind({ id: EXTENSION_ID, url: `${EXTENSION_ORIGIN}service-worker.js` }, EXTENSION_ID, EXTENSION_ORIGIN)).toBe('worker');
    expect(senderKind(contentSender('https://jobs.example/1'), EXTENSION_ID, EXTENSION_ORIGIN)).toBe('content');
  });

  it('calls a content script in a sub-frame a frame (only the autofill script runs there)', () => {
    expect(senderKind({ ...contentSender('https://boards.example/embed'), frameId: 3 }, EXTENSION_ID, EXTENSION_ORIGIN)).toBe('frame');
  });

  it('refuses other extensions, frames without an id and non-web pages', () => {
    expect(senderKind({ ...pageSender(), id: 'another-extension' }, EXTENSION_ID, EXTENSION_ORIGIN)).toBeNull();
    const { frameId: _frameId, ...noFrame } = contentSender('https://jobs.example/1');
    expect(senderKind(noFrame, EXTENSION_ID, EXTENSION_ORIGIN)).toBeNull();
    expect(senderKind({ ...contentSender('about:blank'), frameId: 2 }, EXTENSION_ID, EXTENSION_ORIGIN)).toBeNull();
    expect(senderKind(contentSender('file:///C:/secret.html'), EXTENSION_ID, EXTENSION_ORIGIN)).toBeNull();
    expect(senderKind({ id: EXTENSION_ID, url: 'https://jobs.example/' }, EXTENSION_ID, EXTENSION_ORIGIN)).toBeNull();
    expect(senderKind({ id: EXTENSION_ID, url: 'chrome-extension://zzzz/sidepanel.html' }, EXTENSION_ID, EXTENSION_ORIGIN)).toBeNull();
  });

  it('accepts worker events only from the worker', () => {
    expect(isFromWorker({ id: EXTENSION_ID, url: `${EXTENSION_ORIGIN}service-worker.js` }, EXTENSION_ID, EXTENSION_ORIGIN)).toBe(true);
    expect(isFromWorker(pageSender(), EXTENSION_ID, EXTENSION_ORIGIN)).toBe(false);
    expect(isFromWorker(contentSender('https://jobs.example/1'), EXTENSION_ID, EXTENSION_ORIGIN)).toBe(false);
  });
});

describe('callWorker', () => {
  it('returns the data of an ok reply', async () => {
    const chrome = installFakeChrome();
    chrome.runtime.sendMessage.mockResolvedValueOnce({ ok: true, data: { backendUrl: 'x', paired: false, language: null } });
    await expect(callWorker('settings/get', {})).resolves.toEqual({ backendUrl: 'x', paired: false, language: null });
    expect(chrome.runtime.sendMessage).toHaveBeenCalledWith({ type: 'settings/get', payload: {} });
  });

  it('throws ExtensionError for a failed reply and for a reply of another shape', async () => {
    const chrome = installFakeChrome();
    chrome.runtime.sendMessage.mockResolvedValueOnce({ ok: false, error: { code: 'api', statusName: 'ACCESS_TOKEN_INVALID' } });
    await expect(callWorker('connection/check', { force: true })).rejects.toMatchObject({ code: 'api', statusName: 'ACCESS_TOKEN_INVALID' });
    chrome.runtime.sendMessage.mockResolvedValueOnce('nonsense');
    await expect(callWorker('settings/get', {})).rejects.toBeInstanceOf(ExtensionError);
  });
});
