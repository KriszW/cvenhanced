import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BACKEND, TOKEN, apiError, fakeBackend, json, type FakeBackend } from '../../test/backend';
import { installFakeChrome, pageSender, type FakeChrome } from '../../test/chrome';
import { fixtureDoc } from '../../test/helpers';
import { readProfile } from '../content/profile';
import { profilePageOf } from '../shared/profile';
import type { ProfileView, Reply } from '../shared/messages';
import { dispatch } from './handlers';

const TAB = 7;
const ALEX = 'https://www.linkedin.com/in/alex-example/';
const IMPORT_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e77';

let chrome: FakeChrome;
let backend: FakeBackend;
/** The page the fake tab shows, and the document its content script reads. */
let tabUrl = ALEX;
let tabDoc = 'profile/en/main.html';

function page(type: string, payload: unknown) {
  return dispatch({ type, payload }, pageSender());
}

async function view(type: string): Promise<ProfileView> {
  const reply: Reply<unknown> = await page(type, { tabId: TAB });
  if (!reply.ok) throw new Error(`failed: ${reply.error.code}`);
  return reply.data as ProfileView;
}

beforeEach(async () => {
  chrome = installFakeChrome();
  backend = fakeBackend();
  vi.stubGlobal('fetch', backend.fetch);
  tabUrl = ALEX;
  tabDoc = 'profile/en/main.html';
  chrome.tabs.sendMessage.mockImplementation(((tabId: number, message: { type: string }) => {
    if (tabId !== TAB) return Promise.reject(new Error('no tab'));
    if (message.type === 'content/profilePage') return Promise.resolve({ ok: true, data: { url: tabUrl, profile: profilePageOf(tabUrl) } });
    if (message.type === 'content/readProfile') return Promise.resolve({ ok: true, data: { read: readProfile(fixtureDoc(tabDoc), tabUrl) } });
    return Promise.resolve({ ok: false, error: { code: 'invalid_message' } });
  }) as never);
  await chrome.storage.local.set({ backendUrl: BACKEND, token: TOKEN });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('importing the owner\'s profile', () => {
  it('knows a profile page from its address, and reads nothing before the click', async () => {
    const first = await view('profile/get');
    expect(first).toEqual({ tabId: TAB, page: { profileUrl: ALEX, kind: 'main' }, paired: true, collected: null, sent: null });
    expect(chrome.tabs.sendMessage.mock.calls.map((c) => ((c as unknown[])[1] as { type: string }).type)).toEqual(['content/profilePage']);

    tabUrl = 'https://www.linkedin.com/feed/';
    expect((await view('profile/get')).page).toBeNull();
  });

  it('collects the profile page and its "Show all" page, then sends it and links the review', async () => {
    let shown = await view('profile/read');
    expect(shown.collected?.name).toBe('Alex Example');
    expect(shown.collected?.sections.find((s) => s.section === 'experience')).toEqual({ section: 'experience', count: 3, from: 'main', truncated: true, skipped: 0 });

    tabUrl = `${ALEX}details/experience/`;
    tabDoc = 'profile/en/details-experience.html';
    shown = await view('profile/get');
    expect(shown.page).toEqual({ profileUrl: ALEX, kind: 'experience' });
    // What the profile page gave is still there.
    expect(shown.collected?.sections.map((s) => s.section)).toEqual(['intro', 'about', 'experience', 'education', 'skills', 'certifications', 'languages', 'projects']);
    shown = await view('profile/read');
    expect(shown.collected?.sections.find((s) => s.section === 'experience')).toEqual({ section: 'experience', count: 6, from: 'details', truncated: false, skipped: 0 });

    backend.on('POST', '/api/v1/cv/imports/profile', json(201, { id: IMPORT_ID, format: 'linkedin_profile', file_name: 'www.linkedin.com/in/alex-example',
      file_size: 0, file_available: false, status: 'ready', flags: [], duplicates: [], created_at: '2026-11-28T10:00:00Z' }));
    shown = await view('profile/send');
    expect(shown.sent).toEqual({ importId: IMPORT_ID, reviewUrl: `${BACKEND}/cv-import?import=${IMPORT_ID}` });
    const [call] = backend.calledWith('POST', '/api/v1/cv/imports/profile');
    expect(call?.authorization).toBe(`Bearer ${TOKEN}`);
    const body = call?.body as { profile_url: string; experience: unknown[]; skills: string[]; captured_sections: string[] };
    expect(body.profile_url).toBe(ALEX);
    expect(body.experience).toHaveLength(6);
    expect(body.skills).toEqual(['Go', 'PostgreSQL']);
    expect(body.captured_sections).toContain('experience');
    // The answer never carries the token.
    expect(JSON.stringify(shown)).not.toContain(TOKEN);

    // The link stays (it is the backend's), until the profile is cleared.
    tabUrl = ALEX;
    expect((await view('profile/get')).sent?.importId).toBe(IMPORT_ID);
    shown = await view('profile/clear');
    expect(shown.collected).toBeNull();
    expect(shown.sent).toBeNull();
  });

  it('tells the panel about every change, and about pages the tab loads', async () => {
    await view('profile/read');
    expect(chrome.runtime.sendMessage).toHaveBeenCalledWith({ type: 'event/profileChanged', payload: { tabId: TAB } });
  });

  it('refuses to read a page that is not a profile, or a reading of another profile', async () => {
    tabUrl = 'https://www.linkedin.com/feed/';
    expect(await page('profile/read', { tabId: TAB })).toEqual({ ok: false, error: { code: 'no_profile' } });

    // The content script answers with another profile than the tab shows: refused.
    tabUrl = ALEX;
    chrome.tabs.sendMessage.mockImplementation(((_tab: number, message: { type: string }) =>
      Promise.resolve(
        message.type === 'content/profilePage'
          ? { ok: true, data: { url: ALEX, profile: profilePageOf(ALEX) } }
          : { ok: true, data: { read: readProfile(fixtureDoc('profile/hu/main.html'), 'https://www.linkedin.com/in/minta-kata/') } },
      )) as never);
    expect(await page('profile/read', { tabId: TAB })).toEqual({ ok: false, error: { code: 'no_profile' } });
    expect(await chrome.storage.session.get(null)).toEqual({});
  });

  it('sends nothing without a token or without anything read, and passes the backend\'s refusal on', async () => {
    expect(await page('profile/send', { tabId: TAB })).toEqual({ ok: false, error: { code: 'no_profile' } });
    await view('profile/read');
    backend.on('POST', '/api/v1/cv/imports/profile', apiError(422, 'CV_IMPORT_PROFILE_EMPTY'));
    expect(await page('profile/send', { tabId: TAB })).toEqual({ ok: false, error: { code: 'api', statusName: 'CV_IMPORT_PROFILE_EMPTY' } });

    await chrome.storage.local.remove('token');
    expect((await view('profile/get')).paired).toBe(false);
    expect(await page('profile/send', { tabId: TAB })).toEqual({ ok: false, error: { code: 'not_paired' } });
  });

  it('keeps a few profiles at most, in memory', async () => {
    for (let i = 0; i < 7; i++) {
      tabUrl = `https://www.linkedin.com/in/person-${String(i)}/`;
      await view('profile/read');
    }
    const kept = Object.keys(await chrome.storage.session.get(null)).filter((k) => k.startsWith('profile:'));
    expect(kept).toHaveLength(5);
    expect(chrome.storage.local.dump()).not.toHaveProperty(`profile:${ALEX}`);
  });
});
