// Importing the owner's LinkedIn profile (D-06, D-30): the worker asks the tab's content script
// which profile page the tab shows (from its address), has it read that page when the panel's
// "Read this page" is pressed, collects the sections of every page read for that profile in
// chrome.storage.session, and sends the whole to the backend (POST /api/v1/cv/imports/profile,
// token rules as for every call). The review and apply happen in the web app.
import { ExtensionError, broadcast, callContent, type ProfileSectionView, type ProfileView } from '../shared/messages';
import {
  mergeProfileRead,
  parseProfileRead,
  profilePageOf,
  PROFILE_SECTIONS,
  sectionCount,
  type CollectedProfile,
  type ProfilePageKind,
} from '../shared/profile';
import { requireBackend, send } from './api';
import { askContent } from './content';
import { readCollectedProfile, readConfig, removeCollectedProfile, writeCollectedProfile } from './storage';

const SEND_TIMEOUT_MS = 30_000;

type Page = { profileUrl: string; kind: ProfilePageKind };

/**
 * The profile page the tab shows, asked of its content script (which looks at the address only);
 * null for any other page, and for a tab without the content script.
 */
async function pageOf(tabId: number): Promise<Page | null> {
  try {
    const { url, profile } = await callContent(tabId, 'content/profilePage', {});
    // The worker checks the address itself: the answer must be what that address is.
    const page = profilePageOf(url);
    return page !== null && profile !== null && page.profileUrl === profile.profileUrl && page.kind === profile.kind ? page : null;
  } catch {
    return null;
  }
}

/** The review page of an import in the web app. */
export function reviewUrlOf(backendUrl: string, importId: string): string {
  return `${backendUrl}/cv-import?import=${encodeURIComponent(importId)}`;
}

function sectionsOf(collected: CollectedProfile): ProfileSectionView[] {
  const out: ProfileSectionView[] = [];
  for (const section of PROFILE_SECTIONS) {
    const source = collected.sources[section];
    if (source === undefined) continue;
    out.push({ section, count: sectionCount(collected.capture, section), from: source.from, truncated: source.truncated, skipped: source.skipped });
  }
  return out;
}

async function viewOf(tabId: number, page: Page | null): Promise<ProfileView> {
  const config = await readConfig();
  const view: ProfileView = { tabId, page, paired: config.token !== undefined, collected: null, sent: null };
  if (page === null) return view;
  const collected = await readCollectedProfile(page.profileUrl);
  if (collected === undefined) return view;
  view.collected = { name: collected.capture.name ?? null, sections: sectionsOf(collected), updatedAt: collected.updatedAt };
  // A link to an import of another backend would lead nowhere.
  if (collected.sent !== null && collected.sent.backendUrl === config.backendUrl) {
    view.sent = { importId: collected.sent.importId, reviewUrl: reviewUrlOf(config.backendUrl, collected.sent.importId) };
  }
  return view;
}

export async function profileView(tabId: number): Promise<ProfileView> {
  return viewOf(tabId, await pageOf(tabId));
}

/** "Read this page": the content script reads the page the tab shows now, and only it. */
export async function readProfileTab(tabId: number): Promise<ProfileView> {
  const { url } = await askContent(tabId, 'content/profilePage', {});
  const page = profilePageOf(url);
  if (page === null) throw new ExtensionError('no_profile');
  const { read: raw } = await askContent(tabId, 'content/readProfile', {});
  const read = raw === null ? null : parseProfileRead(raw);
  if (read?.capture.profile_url !== page.profileUrl || read.page !== page.kind) throw new ExtensionError('no_profile');
  const merged = mergeProfileRead(await readCollectedProfile(page.profileUrl), read, Date.now());
  await writeCollectedProfile(merged);
  await broadcast('event/profileChanged', { tabId });
  return viewOf(tabId, page);
}

/** "Clear": forgets what was read of the tab's profile. */
export async function clearProfile(tabId: number): Promise<ProfileView> {
  const page = await pageOf(tabId);
  if (page === null) throw new ExtensionError('no_profile');
  await removeCollectedProfile(page.profileUrl);
  await broadcast('event/profileChanged', { tabId });
  return viewOf(tabId, page);
}

/** "Send to CVEnhanced": the collected profile becomes an import, reviewed in the web app. */
export async function sendProfile(tabId: number): Promise<ProfileView> {
  const backend = await requireBackend();
  const page = await pageOf(tabId);
  if (page === null) throw new ExtensionError('no_profile');
  const collected = await readCollectedProfile(page.profileUrl);
  if (collected === undefined || collected.capture.captured_sections.length === 0) throw new ExtensionError('no_profile');
  const created = await send(() =>
    backend.client.POST('/api/v1/cv/imports/profile', { body: collected.capture, signal: AbortSignal.timeout(SEND_TIMEOUT_MS) }),
  );
  await writeCollectedProfile({ ...collected, sent: { importId: created.id, backendUrl: backend.backendUrl, at: Date.now() } });
  await broadcast('event/profileChanged', { tabId });
  return viewOf(tabId, page);
}

/** A tab finished loading a page: a panel showing it asks again (the page may be another profile page). */
export async function tabLoaded(tabId: number): Promise<void> {
  await broadcast('event/profileChanged', { tabId });
}
