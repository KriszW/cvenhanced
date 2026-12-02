// What the service worker keeps:
// - chrome.storage.local (trusted contexts only, see service-worker.ts): backend address, token,
//   UI language, colour scheme, whether sent applications are added automatically, the tailorings
//   being followed (jobs.ts: ids only, so a browser restart carries on), and when each listing was
//   last marked as applied by the extension (ids and times, sent.ts). The token is read here and in
//   api.ts only, and never leaves the worker.
// - chrome.storage.session (in memory, trusted contexts only by default): the listing per tab,
//   the last connection check and whether the backend has AI, so a restarted worker carries on;
//   per tab the last fill (ids, frames, counts and outcomes, never field values) and the saved
//   listing the panel showed there (for the application page that follows); per tab what the
//   extension knows of an application sent there (the listing the tab showed, a submit waiting for
//   its confirmation, what it did; never what a form held); per profile address what the owner had
//   the panel read of their profile (until the browser closes or Clear).
import type { AutofillListing, AutofillRunView, FillCounts } from '../shared/autofill';
import type { ListingCapture } from '../shared/listing';
import { isColorScheme, type ColorSchemeSetting, type ConnectionStatus, type Language } from '../shared/messages';
import type { CollectedProfile } from '../shared/profile';
import { DEFAULT_BACKEND_URL } from '../shared/settings';

const KEYS = { backendUrl: 'backendUrl', token: 'token', language: 'language', colorScheme: 'colorScheme', autoApplied: 'autoApplied' } as const;
const CONNECTION_KEY = 'connection';
const TAB_PREFIX = 'tab:';
/** Tabs kept at most; the oldest entries go first. */
const MAX_TABS = 100;

export interface StoredConfig {
  backendUrl: string;
  token: string | undefined;
  language: Language | null;
  colorScheme: ColorSchemeSetting;
  /** "Add sent applications to the tracker automatically" (A-09): on unless switched off. */
  autoApplied: boolean;
}

export async function readConfig(): Promise<StoredConfig> {
  const stored = await chrome.storage.local.get([KEYS.backendUrl, KEYS.token, KEYS.language, KEYS.colorScheme, KEYS.autoApplied]);
  const backendUrl = typeof stored[KEYS.backendUrl] === 'string' ? (stored[KEYS.backendUrl] as string) : DEFAULT_BACKEND_URL;
  const token = typeof stored[KEYS.token] === 'string' ? (stored[KEYS.token] as string) : undefined;
  const language = stored[KEYS.language] === 'en' || stored[KEYS.language] === 'hu' ? (stored[KEYS.language] as Language) : null;
  const scheme: unknown = stored[KEYS.colorScheme];
  return { backendUrl, token, language, colorScheme: isColorScheme(scheme) ? scheme : 'system', autoApplied: stored[KEYS.autoApplied] !== false };
}

/** On is the default (the owner asked for it): only "off" is stored. */
export async function writeAutoApplied(enabled: boolean): Promise<void> {
  if (enabled) await chrome.storage.local.remove(KEYS.autoApplied);
  else await chrome.storage.local.set({ [KEYS.autoApplied]: false });
}

export async function writeBackend(backendUrl: string, token: string | undefined): Promise<void> {
  await chrome.storage.local.set({ [KEYS.backendUrl]: backendUrl });
  if (token === undefined) await chrome.storage.local.remove(KEYS.token);
  else await chrome.storage.local.set({ [KEYS.token]: token });
}

export async function forgetToken(): Promise<void> {
  await chrome.storage.local.remove(KEYS.token);
}

export async function writeLanguage(language: Language | null): Promise<void> {
  if (language === null) await chrome.storage.local.remove(KEYS.language);
  else await chrome.storage.local.set({ [KEYS.language]: language });
}

export async function writeColorScheme(scheme: ColorSchemeSetting): Promise<void> {
  if (scheme === 'system') await chrome.storage.local.remove(KEYS.colorScheme);
  else await chrome.storage.local.set({ [KEYS.colorScheme]: scheme });
}

export interface TabEntry {
  capture: ListingCapture;
  edited: boolean;
  stored_at: number;
  /** The document the listing was read from, when known (content script reports). */
  documentId?: string;
}

export async function readTab(tabId: number): Promise<TabEntry | undefined> {
  const key = `${TAB_PREFIX}${String(tabId)}`;
  const stored = await chrome.storage.session.get(key);
  return stored[key] as TabEntry | undefined;
}

export async function writeTab(tabId: number, entry: TabEntry): Promise<void> {
  await chrome.storage.session.set({ [`${TAB_PREFIX}${String(tabId)}`]: entry });
  const all = await chrome.storage.session.get(null);
  const tabs = Object.entries(all).filter(([key]) => key.startsWith(TAB_PREFIX)) as [string, TabEntry][];
  if (tabs.length > MAX_TABS) {
    tabs.sort((a, b) => a[1].stored_at - b[1].stored_at);
    await chrome.storage.session.remove(tabs.slice(0, tabs.length - MAX_TABS).map(([key]) => key));
  }
}

export async function removeTab(tabId: number): Promise<void> {
  await chrome.storage.session.remove(`${TAB_PREFIX}${String(tabId)}`);
}

export interface CachedConnection {
  status: ConnectionStatus;
  checked_at: number;
}

export async function readConnection(): Promise<CachedConnection | undefined> {
  const stored = await chrome.storage.session.get(CONNECTION_KEY);
  return stored[CONNECTION_KEY] as CachedConnection | undefined;
}

export async function writeConnection(value: CachedConnection | undefined): Promise<void> {
  if (value === undefined) await chrome.storage.session.remove(CONNECTION_KEY);
  else await chrome.storage.session.set({ [CONNECTION_KEY]: value });
}

const AI_STATUS_KEY = 'aiStatus';

/** The backend's last answer to "is AI configured" (GET /api/v1/info). */
export interface AiStatus {
  backendUrl: string;
  configured: boolean;
  checked_at: number;
}

export async function readAiStatus(): Promise<AiStatus | undefined> {
  const stored = await chrome.storage.session.get(AI_STATUS_KEY);
  return stored[AI_STATUS_KEY] as AiStatus | undefined;
}

export async function writeAiStatus(value: AiStatus): Promise<void> {
  await chrome.storage.session.set({ [AI_STATUS_KEY]: value });
}

const AUTOFILL_PREFIX = 'autofill:';
const REMEMBER_PREFIX = 'remember:';

/** One frame of a tab that took part in a fill (its document, the key prefix of its fields). */
export interface AutofillFrame {
  documentId: string;
  frameId: number;
  prefix: string;
  counts: FillCounts;
  attention: number;
}

/** The last fill of a tab (chrome.storage.session): ids, counts and outcomes, never field values. */
export interface AutofillSession {
  view: AutofillRunView;
  frames: AutofillFrame[];
  /** The frame that shows the marks bar, or null when none could. */
  barDocumentId: string | null;
  barClosed: boolean;
  /** The position of "Next field to review" over all frames' fields that need a look. */
  cursor: number;
  pageUrl: string;
  /** The page's title when it was filled (a listing saved from the application page alone is named after it). */
  pageTitle?: string;
  language: string;
}

export async function readAutofill(tabId: number): Promise<AutofillSession | undefined> {
  const key = `${AUTOFILL_PREFIX}${String(tabId)}`;
  const stored = await chrome.storage.session.get(key);
  return stored[key] as AutofillSession | undefined;
}

export async function writeAutofill(tabId: number, session: AutofillSession): Promise<void> {
  await chrome.storage.session.set({ [`${AUTOFILL_PREFIX}${String(tabId)}`]: session });
}

export async function removeAutofill(tabId: number): Promise<void> {
  await chrome.storage.session.remove(`${AUTOFILL_PREFIX}${String(tabId)}`);
}

/**
 * The saved listing the side panel last showed in a tab (or in the tab that opened it), so a fill
 * on the application page that follows is for that listing.
 */
export interface RememberedListing {
  listing: AutofillListing;
  at: number;
  /** The listing's own origins (its page, canonical address and apply link): pages there belong to it. */
  origins: string[];
  /** The tab was opened from the tab that showed the listing (an "Apply" link in a new tab). */
  inherited: boolean;
}

export async function readRemembered(tabId: number): Promise<RememberedListing | undefined> {
  const key = `${REMEMBER_PREFIX}${String(tabId)}`;
  const stored = await chrome.storage.session.get(key);
  return stored[key] as RememberedListing | undefined;
}

export async function writeRemembered(tabId: number, value: RememberedListing): Promise<void> {
  await chrome.storage.session.set({ [`${REMEMBER_PREFIX}${String(tabId)}`]: value });
}

export async function removeRemembered(tabId: number): Promise<void> {
  await chrome.storage.session.remove(`${REMEMBER_PREFIX}${String(tabId)}`);
}

const PROFILE_PREFIX = 'profile:';
/** Profiles kept at most (one is the owner's; a few for a profile read by mistake); the oldest go first. */
const MAX_PROFILES = 5;

/** What was read of one profile in this browser session (chrome.storage.session), by its address. */
export async function readCollectedProfile(profileUrl: string): Promise<CollectedProfile | undefined> {
  const key = `${PROFILE_PREFIX}${profileUrl}`;
  const stored = await chrome.storage.session.get(key);
  return stored[key] as CollectedProfile | undefined;
}

export async function writeCollectedProfile(profile: CollectedProfile): Promise<void> {
  await chrome.storage.session.set({ [`${PROFILE_PREFIX}${profile.capture.profile_url}`]: profile });
  const all = await chrome.storage.session.get(null);
  const profiles = Object.entries(all).filter(([key]) => key.startsWith(PROFILE_PREFIX)) as [string, CollectedProfile][];
  if (profiles.length > MAX_PROFILES) {
    profiles.sort((a, b) => a[1].updatedAt - b[1].updatedAt);
    await chrome.storage.session.remove(profiles.slice(0, profiles.length - MAX_PROFILES).map(([key]) => key));
  }
}

export async function removeCollectedProfile(profileUrl: string): Promise<void> {
  await chrome.storage.session.remove(`${PROFILE_PREFIX}${profileUrl}`);
}

const SENT_PREFIX = 'sent:';
/** Tabs whose sent-application state is kept at most; the oldest go first. */
const MAX_SENT_TABS = 100;
const SENT_RECENT_KEY = 'sentRecent';

/** A tab's sent-application state (chrome.storage.session; see sent.ts): listing context, a submit waiting, the outcome. */
export async function readSentTab<T>(tabId: number): Promise<T | undefined> {
  const key = `${SENT_PREFIX}${String(tabId)}`;
  const stored = await chrome.storage.session.get(key);
  return stored[key] as T | undefined;
}

export async function writeSentTab(tabId: number, value: { updatedAt: number }): Promise<void> {
  await chrome.storage.session.set({ [`${SENT_PREFIX}${String(tabId)}`]: value });
  const all = await chrome.storage.session.get(null);
  const tabs = Object.entries(all).filter(([key]) => key.startsWith(SENT_PREFIX)) as [string, { updatedAt: number }][];
  if (tabs.length > MAX_SENT_TABS) {
    tabs.sort((a, b) => a[1].updatedAt - b[1].updatedAt);
    await chrome.storage.session.remove(tabs.slice(0, tabs.length - MAX_SENT_TABS).map(([key]) => key));
  }
}

export async function removeSentTab(tabId: number): Promise<void> {
  await chrome.storage.session.remove(`${SENT_PREFIX}${String(tabId)}`);
}

/**
 * When the extension last marked (or suggested) each listing (chrome.storage.local, so a browser
 * restart keeps it): listing ids or page keys and times, nothing else. A second signal for the
 * same listing within a day does nothing.
 */
export async function readSentRecent(): Promise<Record<string, number>> {
  const stored = await chrome.storage.local.get(SENT_RECENT_KEY);
  const raw: unknown = stored[SENT_RECENT_KEY];
  if (typeof raw !== 'object' || raw === null) return {};
  return Object.fromEntries(Object.entries(raw).filter((e): e is [string, number] => typeof e[1] === 'number'));
}

export async function writeSentRecent(value: Record<string, number>): Promise<void> {
  if (Object.keys(value).length === 0) await chrome.storage.local.remove(SENT_RECENT_KEY);
  else await chrome.storage.local.set({ [SENT_RECENT_KEY]: value });
}
