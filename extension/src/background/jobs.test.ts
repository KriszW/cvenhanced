import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiError, BACKEND, fakeBackend, json, LISTING_ID, readyTailoring, TAILORING_ID, tailoring, TOKEN, type FakeBackend } from '../../test/backend';
import { installFakeChrome, type FakeChrome } from '../../test/chrome';
import { follow, MAX_AGE_MS, MAX_FAILURES, onNotificationClicked, pollNow, POLL_ALARM, readJobs, resetPollerForTests, type PollJob } from './jobs';

let chrome: FakeChrome;
let backend: FakeBackend;

const job = (extra: Partial<PollJob> = {}): Omit<PollJob, 'failures' | 'startedAt'> & { startedAt?: number } => ({
  tailoringId: TAILORING_ID,
  listingId: LISTING_ID,
  target: 'cv',
  backendUrl: BACKEND,
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  status: 'pending',
  ...extra,
});

const tailoringEvent = { type: 'event/tailoringChanged', payload: { listingId: LISTING_ID, tailoringId: TAILORING_ID } };
const letter = (status: 'pending' | 'running' | 'ready' | 'failed', revision = status === 'ready' ? 1 : 0) => ({
  status,
  tone: 'formal' as const,
  length: 'medium' as const,
  language: 'en',
  revision,
  created_at: '2026-11-28T10:00:00Z',
  updated_at: '2026-11-28T10:00:00Z',
});

/** The panel is closed: nobody answers the worker's broadcasts. */
function panelClosed(): void {
  chrome.runtime.sendMessage.mockRejectedValue(new Error('Could not establish connection. Receiving end does not exist.'));
}

/** A panel shows the listing and answers that it does. */
function panelShowsListing(): void {
  chrome.runtime.sendMessage.mockResolvedValue({ shown: true });
}

beforeEach(async () => {
  chrome = installFakeChrome();
  backend = fakeBackend();
  vi.stubGlobal('fetch', backend.fetch);
  resetPollerForTests();
  await chrome.storage.local.set({ backendUrl: BACKEND, token: TOKEN });
});

afterEach(() => {
  resetPollerForTests();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('following a tailoring', () => {
  it('goes pending → running → ready, telling the panels at every step', async () => {
    panelShowsListing();
    await follow(job());
    expect(chrome.alarms.all.get(POLL_ALARM)).toEqual({ name: POLL_ALARM, periodInMinutes: 0.5 });

    backend.once('GET', '/api/v1/tailorings/{id}', json(200, tailoring({ status: 'pending' })));
    await pollNow();
    expect(chrome.runtime.sendMessage).not.toHaveBeenCalled();

    backend.once('GET', '/api/v1/tailorings/{id}', json(200, tailoring({ status: 'running' })));
    await pollNow();
    expect(chrome.runtime.sendMessage).toHaveBeenLastCalledWith(tailoringEvent);
    expect((await readJobs())[`cv:${TAILORING_ID}`]?.status).toBe('running');

    backend.once('GET', '/api/v1/tailorings/{id}', json(200, readyTailoring()));
    await pollNow();
    expect(chrome.runtime.sendMessage).toHaveBeenCalledTimes(2);
    expect(await readJobs()).toEqual({});
    expect(chrome.alarms.all.has(POLL_ALARM)).toBe(false);
    // The panel showed it: no notification.
    expect(chrome.notifications.create).not.toHaveBeenCalled();
    expect(backend.calls.every((c) => c.path === `/api/v1/tailorings/${TAILORING_ID}` && c.authorization === `Bearer ${TOKEN}`)).toBe(true);
  });

  it('notifies when no panel shows the listing, and a click opens the tailoring in the web app', async () => {
    panelClosed();
    await follow(job());
    backend.once('GET', '/api/v1/tailorings/{id}', json(200, readyTailoring()));
    await pollNow();
    expect(chrome.notifications.create).toHaveBeenCalledWith(`tailoring:${TAILORING_ID}`, {
      type: 'basic',
      iconUrl: chrome.runtime.getURL('icons/icon-128.png'),
      title: 'Your tailored CV is ready',
      message: 'Senior Go Engineer at Example Systems Kft.',
      contextMessage: 'Download it from the side panel, or click here to open it in CVEnhanced.',
      priority: 0,
    });

    await onNotificationClicked(`tailoring:${TAILORING_ID}`);
    expect(chrome.tabs.create).toHaveBeenCalledWith({ url: `${BACKEND}/tailoring?id=${TAILORING_ID}` });
    expect(chrome.notifications.clear).toHaveBeenCalledWith(`tailoring:${TAILORING_ID}`);
    await onNotificationClicked('something-else');
    expect(chrome.tabs.create).toHaveBeenCalledTimes(1);
  });

  it('notifies a failure in the language chosen in the options', async () => {
    panelClosed();
    await chrome.storage.local.set({ language: 'hu' });
    await follow(job({ company: '' }));
    backend.once('GET', '/api/v1/tailorings/{id}', json(200, tailoring({ status: 'failed', error_code: 'AI_TIMEOUT' })));
    await pollNow();
    expect(chrome.notifications.create).toHaveBeenCalledWith(
      `tailoring:${TAILORING_ID}`,
      expect.objectContaining({ title: 'A testreszabás nem sikerült', message: 'Senior Go Engineer', contextMessage: 'Nyisd meg az oldalpanelt az újrapróbáláshoz.' }),
    );
    expect(await readJobs()).toEqual({});
  });

  it('follows a cover letter until it is written', async () => {
    panelClosed();
    await follow(job({ target: 'cover_letter' }));
    backend.once('GET', '/api/v1/tailorings/{id}', json(200, readyTailoring({ cover_letter: letter('running') })));
    await pollNow();
    expect(chrome.notifications.create).not.toHaveBeenCalled();
    backend.once('GET', '/api/v1/tailorings/{id}', json(200, readyTailoring({ cover_letter: letter('ready') })));
    await pollNow();
    expect(chrome.notifications.create).toHaveBeenCalledWith(`tailoring:${TAILORING_ID}`, expect.objectContaining({ title: 'Your cover letter is ready' }));
    expect(await readJobs()).toEqual({});
  });

  it('keeps going through a backend that does not answer, and gives up after many misses', async () => {
    panelClosed();
    await follow(job());
    backend.fetch.mockRejectedValue(new TypeError('Failed to fetch'));
    await pollNow();
    expect((await readJobs())[`cv:${TAILORING_ID}`]?.failures).toBe(1);
    for (let i = 1; i < MAX_FAILURES; i++) await pollNow();
    expect(await readJobs()).toEqual({});
    expect(chrome.notifications.create).not.toHaveBeenCalled();
  });

  it('drops a tailoring that is gone, one of another backend, one without a token, and an old one', async () => {
    backend.on('GET', '/api/v1/tailorings/{id}', apiError(404, 'TAILORING_NOT_FOUND'));
    await follow(job());
    await pollNow();
    expect(await readJobs()).toEqual({});

    backend.on('GET', '/api/v1/tailorings/{id}', json(200, tailoring({ status: 'running' })));
    await follow(job({ backendUrl: 'http://localhost:9999' }));
    await pollNow();
    expect(await readJobs()).toEqual({});

    await follow(job({ startedAt: Date.now() - MAX_AGE_MS - 1 }));
    await pollNow();
    expect(await readJobs()).toEqual({});

    await follow(job());
    await chrome.storage.local.remove('token');
    await pollNow();
    expect(await readJobs()).toEqual({});
    expect(chrome.notifications.create).not.toHaveBeenCalled();
  });

  it('never loses a job added while a poll waits for the backend', async () => {
    let answer: (response: Response) => void = () => undefined;
    backend.fetch.mockImplementationOnce(() => new Promise<Response>((resolve) => (answer = resolve)));
    await follow(job());
    const polling = pollNow();
    await vi.waitFor(() => {
      expect(backend.fetch).toHaveBeenCalled();
    });
    const otherId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e51';
    await follow(job({ tailoringId: otherId }));
    answer(json(200, tailoring({ status: 'running' })));
    await polling;
    expect(Object.keys(await readJobs()).sort()).toEqual([`cv:${TAILORING_ID}`, `cv:${otherId}`].sort());
  });

  it('polls every 2 seconds at first, then every 5, by itself', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
    backend.on('GET', '/api/v1/tailorings/{id}', json(200, tailoring({ status: 'running' })));
    await follow(job());
    await vi.advanceTimersByTimeAsync(2_000);
    expect(backend.fetch).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(2_000);
    expect(backend.fetch).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(60_000);
    const calls = backend.fetch.mock.calls.length;
    await vi.advanceTimersByTimeAsync(5_000);
    expect(backend.fetch.mock.calls.length).toBe(calls + 1);
  });
});

describe('a restarted service worker', () => {
  it('carries on with the jobs an earlier worker stored, and notifies when they are done', async () => {
    panelClosed();
    // What the previous worker left behind (chrome.storage.local survives restarts).
    await chrome.storage.local.set({
      tailoringJobs: {
        [`cv:${TAILORING_ID}`]: { ...job({ status: 'running' }), startedAt: Date.now() - 20_000, failures: 0 },
      },
    });
    backend.on('GET', '/api/v1/tailorings/{id}', json(200, readyTailoring()));

    vi.resetModules();
    const fresh = await import('./jobs');
    fresh.resetPollerForTests();
    await import('./service-worker');

    await vi.waitFor(() => {
      expect(chrome.notifications.create).toHaveBeenCalledWith(`tailoring:${TAILORING_ID}`, expect.objectContaining({ title: 'Your tailored CV is ready' }));
    });
    expect(await fresh.readJobs()).toEqual({});
    fresh.resetPollerForTests();
  });

  it('wakes from the alarm and polls', async () => {
    panelClosed();
    vi.resetModules();
    const fresh = await import('./jobs');
    await import('./service-worker');
    await fresh.follow(job());
    backend.on('GET', '/api/v1/tailorings/{id}', json(200, readyTailoring()));
    const calls = backend.fetch.mock.calls.length;
    for (const listener of chrome.alarms.onAlarm.listeners) listener({ name: POLL_ALARM, scheduledTime: Date.now() });
    await vi.waitFor(() => {
      expect(backend.fetch.mock.calls.length).toBeGreaterThan(calls);
      expect(chrome.notifications.create).toHaveBeenCalled();
    });
    fresh.resetPollerForTests();
  });

  it('clears a left-over alarm when nothing is followed', async () => {
    await chrome.alarms.create(POLL_ALARM, { periodInMinutes: 0.5 });
    vi.resetModules();
    const fresh = await import('./jobs');
    await fresh.resumePolling();
    expect(chrome.alarms.all.has(POLL_ALARM)).toBe(false);
  });
});
