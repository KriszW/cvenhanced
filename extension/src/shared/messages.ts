// Every message between the extension's contexts, in one place (D-26):
// - WorkerRequests: sent to the service worker by content scripts and by extension pages;
// - ContentRequests: sent by the service worker to the content script of one tab;
// - PageEvents: broadcast by the service worker to open extension pages (panel, options).
// Each type states which sender may send it; every receiver validates the message and the
// sender before it acts (validate*, senderKind). Adding a type means adding it to the map, to its
// validator table and to its handler table: the compiler insists on all three.
import type { components } from './api/schema.gen';
import { BAR_ACTIONS, FORM_LIMITS, type AutofillView, type BarAction, type BarState, type FieldFill, type FilePayload, type FillCounts, type FrameApplied, type FrameScan, type LearnItem } from './autofill';
import { isHttpUrl, parseListingCapture, type ListingCapture } from './listing';
import type { ProfilePageKind, ProfileRead, ProfileSection } from './profile';

export const LANGUAGES = ['en', 'hu'] as const;
export type Language = (typeof LANGUAGES)[number];
/** The colour scheme of the extension's pages and the autofill bar: the browser's (default), or one of the two. */
export const COLOR_SCHEMES = ['system', 'light', 'dark'] as const;
export type ColorSchemeSetting = (typeof COLOR_SCHEMES)[number];
export type ScanMode = 'auto' | 'generic';

type Schemas = components['schemas'];
export type ListingStatus = Schemas['ListingStatus'];
export type ListingStatusOrigin = Schemas['ListingStatusOrigin'];
export type TailoringStatus = Schemas['TailoringStatus'];
export type CvTemplateId = Schemas['CvTemplateId'];
export type ExportFormat = Schemas['CvExportFormat'];

/** Every template of the contract; the record makes the compiler notice a new one. */
const TEMPLATE_SET: Record<CvTemplateId, true> = { ats_classic: true, modern_two_column: true, compact: true };
export const CV_TEMPLATE_IDS = Object.keys(TEMPLATE_SET) as CvTemplateId[];
/** Target page lengths accepted by POST /api/v1/tailorings; null means no page limit. */
export const TARGET_PAGE_OPTIONS = [1, 2, 3, 4] as const;
export const DEFAULT_TARGET_PAGES = 2;
const FORMAT_SET: Record<ExportFormat, true> = { pdf: true, docx: true };
export const EXPORT_FORMATS = Object.keys(FORMAT_SET) as ExportFormat[];
/** What can be downloaded of a tailoring. */
export type ExportDocument = 'cv' | 'cover_letter';

/** The listing the service worker holds for one tab. */
export interface TabListing {
  tabId: number;
  capture: ListingCapture | null;
  /** True once the user corrected fields in the panel; automatic rescans then keep the edit. */
  edited: boolean;
}

export interface SettingsView {
  backendUrl: string;
  /** Whether a token is stored. The token itself never leaves the service worker. */
  paired: boolean;
  /** The chosen UI language, or null to follow the browser. */
  language: Language | null;
  /** The chosen colour scheme; `system` follows the browser (prefers-color-scheme). */
  colorScheme: ColorSchemeSetting;
  /** "Add sent applications to the tracker automatically" (A-09); on unless the owner switched it off. */
  autoApplied: boolean;
}

export type ConnectionStatus =
  | { state: 'not_paired'; backendUrl: string }
  | { state: 'connected'; backendUrl: string; displayName: string; authMethod: 'token' | 'owner_mode' | 'session' }
  | { state: 'failed'; backendUrl: string; error: ErrorCode; statusName?: string };

/** A listing as the backend saved it (from the lookup, a save or a status change). */
export interface SavedListing {
  id: string;
  status: ListingStatus;
  /** When the owner applied (RFC 3339), or null. */
  appliedAt: string | null;
  /** Who set the current status: `extension_auto` when the extension marked it applied by itself (A-09). */
  statusOrigin: ListingStatusOrigin;
}

/**
 * What the extension did about an application the owner sent in a tab (A-09), for the side panel:
 * marked the listing as applied (by itself, or on the owner's click on a suggestion), or asks
 * "Did you just apply?".
 */
export type SentOutcomeView =
  | {
      kind: 'marked';
      listingId: string;
      title: string;
      company: string;
      /** When the application was sent (RFC 3339). */
      appliedAt: string;
      /** Marked by the extension itself (not on the owner's click). */
      auto: boolean;
      /** Saved from the application page alone: details for the owner to complete. */
      minimal: boolean;
      undone: boolean;
      /** The listing in the web app's tracker. */
      trackerUrl: string;
    }
  | { kind: 'suggested'; title: string; company: string; sentAt: string };

export interface SentView {
  tabId: number;
  paired: boolean;
  autoApplied: boolean;
  outcome: SentOutcomeView | null;
}

/** The checked match of a ready tailoring and the start of the tailored CV, for the panel's result. */
export interface TailoringResult {
  score: number;
  matchedKeywords: string[];
  missingKeywords: string[];
  requirements: { requirement: string; covered: boolean }[];
  notes: string[];
  /** How many AI changes the honesty check reverted (D-09). */
  revertedChanges: number;
  headline: string;
  summary: string;
  /** The first bullet points of the tailored work experience, in the CV's order. */
  highlights: string[];
}

export interface CoverLetterView {
  status: TailoringStatus;
  errorCode: string | null;
  /** Whether a letter text exists (it can be downloaded), also while a new one is being written. */
  available: boolean;
}

export interface TailoringView {
  id: string;
  listingId: string;
  status: TailoringStatus;
  /** The catalogue status name of a failed tailoring. */
  errorCode: string | null;
  language: string;
  templateId: CvTemplateId;
  /** Requested target PDF page count (1..4), or null when unlimited. */
  targetPages: number | null;
  /** Measured PDF page count of the tailored CV, or null when not yet measured. */
  pageCount: number | null;
  /** Only when ready. */
  result: TailoringResult | null;
  coverLetter: CoverLetterView | null;
  /** The tailoring's page in the web app. */
  webUrl: string;
}

/** The keyword match without AI (GET /api/v1/tailorings/match-preview). */
export interface MatchPreviewView {
  score: number;
  keywords: string[];
  matchedKeywords: string[];
  missingKeywords: string[];
}

/** What the backend knows about the listing of one tab: the panel's tracker and CV section. */
export interface RemoteListing {
  /** False while no token is stored; then nothing was asked. */
  paired: boolean;
  backendUrl: string;
  /** GET /api/v1/info's ai_configured; null when it could not be asked. */
  aiConfigured: boolean | null;
  /** The saved listing of this page, or null when it is not saved. */
  listing: SavedListing | null;
  /** The listing's newest tailoring, or null. */
  tailoring: TailoringView | null;
  /** The keyword match without AI: only while AI is not configured and the listing is saved. */
  matchPreview: MatchPreviewView | null;
  /** Why the match preview is missing although it was asked for (a catalogue status name). */
  matchPreviewError: string | null;
}

/** "Extract with AI": the listing as the AI read it from the page, for the user to check. */
export interface ListingExtraction {
  capture: ListingCapture;
  /** Items and facts the backend dropped because the page does not contain them. */
  dropped: number;
  /** One-line fields dropped for the same reason (title, company, location, salary_text). */
  droppedFields: string[];
}

/** One section of a profile as the panel lists it: how many entries, from which page. */
export interface ProfileSectionView {
  section: ProfileSection;
  count: number;
  from: 'main' | 'details';
  /** The profile page showed only the first entries: its "Show all" page has the rest. */
  truncated: boolean;
  /** Entries the page showed that could not be read. */
  skipped: number;
}

/** The tab's profile page and what was read of that profile in this browser session. */
export interface ProfileView {
  tabId: number;
  /** The profile page the tab shows, or null when it shows none. */
  page: { profileUrl: string; kind: ProfilePageKind } | null;
  /** Whether a token is stored (sending needs one). */
  paired: boolean;
  collected: { name: string | null; sections: ProfileSectionView[]; updatedAt: number } | null;
  /** The import the last "Send to CVEnhanced" made, and its review page in the web app. */
  sent: { importId: string; reviewUrl: string } | null;
}

/** The visible text of a page, for "Extract with AI". */
export interface PageText {
  url: string;
  title: string;
  text: string;
  lang: string;
}

export const ERROR_CODES = [
  'invalid_message',
  'forbidden_sender',
  'invalid_backend_url',
  'invalid_token',
  'not_paired',
  'permission_missing',
  'network',
  'api',
  'tab_unavailable',
  'no_listing',
  'page_empty',
  'download_failed',
  'download_too_large',
  'no_form',
  'no_fill',
  'no_profile',
  'internal',
] as const;
export type ErrorCode = (typeof ERROR_CODES)[number];

type Empty = Record<string, never>;

export interface WorkerRequests {
  /** Content script: what this tab shows now (null: no listing). */
  'listing/report': { request: { capture: ListingCapture | null }; response: { stored: boolean } };
  'listing/get': { request: { tabId: number }; response: TabListing };
  /** Rescan the tab; `generic` forces the generic extractor ("Scan this page"). */
  'listing/scan': { request: { tabId: number; mode: ScanMode }; response: TabListing };
  /** The user's corrected fields from the panel's Edit mode. */
  'listing/update': { request: { tabId: number; capture: ListingCapture }; response: TabListing };
  'settings/get': { request: Empty; response: SettingsView };
  /** Backend address and, optionally, a new token (the options page asked for the host permission). */
  'settings/save': { request: { backendUrl: string; token?: string }; response: SettingsView };
  'settings/language': { request: { language: Language | null }; response: SettingsView };
  'settings/forgetToken': { request: Empty; response: SettingsView };
  'settings/colorScheme': { request: { colorScheme: ColorSchemeSetting }; response: SettingsView };
  /** GET /api/v1/me with the token; `force` skips the one-minute cache. */
  'connection/check': { request: { force: boolean }; response: ConnectionStatus };
  /** What the backend knows about the tab's listing: saved, applied, its newest tailoring. */
  'listing/lookup': { request: { tabId: number }; response: RemoteListing };
  /** Saves (or merges) the tab's listing, with the user's edits, in the backend. */
  'listing/save': { request: { tabId: number }; response: RemoteListing };
  /** Saves the listing if needed and moves it to "applied" in the tracker. */
  'listing/markApplied': { request: { tabId: number }; response: RemoteListing };
  /** Sends the page's visible text to the backend's AI extraction; stores nothing. */
  'listing/extract': { request: { tabId: number }; response: ListingExtraction };
  /**
   * The one click (A-02): save the listing, start tailoring, and let the worker follow it. Without
   * AI the answer carries the keyword match instead. null: the listing's language / the main CV's
   * template / no target page limit.
   */
  'tailoring/start': {
    request: { tabId: number; language: string | null; templateId: CvTemplateId | null; targetPages: number | null };
    response: RemoteListing;
  };
  'tailoring/retry': { request: { tabId: number; tailoringId: string }; response: RemoteListing };
  /** Writes a (new) cover letter for a ready tailoring. */
  'tailoring/coverLetter': { request: { tabId: number; tailoringId: string }; response: RemoteListing };
  /** Fetches an export with the token and saves it with chrome.downloads under the backend's name. */
  'tailoring/download': {
    request: { tailoringId: string; document: ExportDocument; format: ExportFormat };
    response: { filename: string };
  };
  /** The tab's last fill and the listing the next one would be for. */
  'autofill/status': { request: { tabId: number }; response: AutofillView };
  /**
   * "Fill application" (A-03, D-15): reads the form in every frame the extension may reach, asks
   * the backend for a plan, fills it in and marks the fields. Never submits anything. `overwrite`:
   * also replace values the fields hold already.
   */
  'autofill/fill': { request: { tabId: number; overwrite: boolean }; response: AutofillView };
  /** Puts back what the fields held before the last fill. */
  'autofill/undo': { request: { tabId: number }; response: AutofillView };
  /** Scrolls to the next field that needs a look (review, missing, sensitive). */
  'autofill/next': { request: { tabId: number }; response: { found: boolean } };
  /** "Save answers" (D-16): the owner's answers to open questions go to the answer library. */
  'autofill/save': { request: { tabId: number }; response: AutofillView };
  /** A frame's marks changed (the owner filled or edited a marked field). */
  'autofill/frameUpdate': { request: { runId: string; counts: FillCounts; attention: number }; response: { accepted: boolean } };
  /** A button of the marks bar on the page. */
  'autofill/barAction': { request: { runId: string; action: BarAction }; response: { done: boolean } };
  /** The tab's profile page (from its address) and what was read of that profile so far. */
  'profile/get': { request: { tabId: number }; response: ProfileView };
  /** "Read this page": the content script reads the profile page the tab shows, on this click only. */
  'profile/read': { request: { tabId: number }; response: ProfileView };
  /** Forgets what was read of the tab's profile. */
  'profile/clear': { request: { tabId: number }; response: ProfileView };
  /** "Send to CVEnhanced": POST /api/v1/cv/imports/profile with what was read. */
  'profile/send': { request: { tabId: number }; response: ProfileView };
  /**
   * The autofill script, in a frame of a form it filled: the owner sent that form (a trusted submit)
   * or pressed its send button (`click`; the worker waits for the page to move on). Counts only.
   */
  'sent/signal': { request: { runId: string; kind: 'submit' | 'click'; fieldCount: number; cvAttached: boolean }; response: { accepted: boolean } };
  /** The content script (top frame): the owner sent a form that looks like an application form. Counts only. */
  'sent/submit': { request: { fieldCount: number; cvAttached: boolean; referrer: string }; response: { accepted: boolean } };
  /** The content script (top frame): the page confirms an application ("Thank you for applying"). */
  'sent/confirmed': { request: Empty; response: { accepted: boolean } };
  /** What the extension did about an application sent in the tab. */
  'sent/status': { request: { tabId: number }; response: SentView };
  /** Undo: the listing back to its previous status (origin extension_manual). */
  'sent/undo': { request: { tabId: number }; response: SentView };
  /** "Mark as applied" on the suggestion "Did you just apply?" (origin extension_manual). */
  'sent/accept': { request: { tabId: number }; response: SentView };
  /** Hides the panel's note (a suggestion or a mark); the same listing is not suggested again that day. */
  'sent/dismiss': { request: { tabId: number }; response: SentView };
  'settings/autoApplied': { request: { enabled: boolean }; response: SettingsView };
}
export type WorkerRequestType = keyof WorkerRequests;

export interface ContentRequests {
  'content/scan': { request: { mode: ScanMode }; response: { capture: ListingCapture | null } };
  /** Is the document still there, and where is it now? */
  'content/ping': { request: Empty; response: { url: string } };
  /** The page's visible main text (at most 60 000 characters), for "Extract with AI". */
  'content/pageText': { request: Empty; response: PageText };
  /** Which profile page the document shows, from its address only (nothing of the page is read). */
  'content/profilePage': { request: Empty; response: { url: string; profile: { profileUrl: string; kind: ProfilePageKind } | null } };
  /** Reads the profile page the document shows (the panel's "Read this page"). */
  'content/readProfile': { request: Empty; response: { read: ProfileRead | null } };
  /**
   * The tab may hold an application (a known listing, an application sent there): listen for the
   * owner sending a form, and say whether the page confirms an application; `confirm` also watches
   * a while for a confirmation that renders late.
   */
  'content/sentWatch': { request: { confirm: boolean }; response: { url: string; armed: boolean; confirmed: boolean } };
}
export type ContentRequestType = keyof ContentRequests;

/**
 * Sent by the service worker to the autofill script it injected into one frame (one document) of
 * a tab. The detector's content script ignores them, and the autofill script ignores the
 * detector's `content/*` requests.
 */
export interface AutofillRequests {
  /** The frame's form fields (visible ones only; filled ones only with `overwrite`). */
  'autofill/scan': { request: { overwrite: boolean }; response: FrameScan };
  /** Fills the frame's fields of the plan and marks them. */
  'autofill/apply': {
    request: { runId: string; fills: FieldFill[]; files: FilePayload[]; overwrite: boolean };
    response: FrameApplied;
  };
  /** Puts back what the run changed. */
  'autofill/undo': { request: { runId: string }; response: { restored: number } };
  /** Scrolls to and focuses the frame's n-th field that needs a look. */
  'autofill/focus': { request: { runId: string; index: number }; response: { found: boolean } };
  /** The owner's answers to open questions, as they are now (D-16). Never sensitive ones. */
  'autofill/collect': { request: { runId: string }; response: { items: LearnItem[] } };
  /** Shows or updates the marks bar (only in the frame chosen for it). */
  'autofill/bar': { request: BarState; response: { shown: boolean } };
  /** Removes the marks and the bar; the values stay. */
  'autofill/clear': { request: Empty; response: { cleared: boolean } };
  /** Is this document still the one that holds the run? */
  'autofill/ping': { request: { runId: string }; response: { alive: boolean } };
}
export type AutofillRequestType = keyof AutofillRequests;

export interface PageEvents {
  'event/listingChanged': { tabId: number };
  'event/settingsChanged': Empty;
  /**
   * A followed tailoring (or its cover letter) moved on. A panel that shows this listing answers
   * `{ shown: true }`; without such an answer the worker notifies the user (chrome.notifications).
   */
  'event/tailoringChanged': { listingId: string; tailoringId: string };
  /** The tab's fill changed (filled, undone, answers saved, the owner edited a marked field). */
  'event/autofillChanged': { tabId: number };
  /** What was read of the tab's profile changed, or the tab loaded another page. */
  'event/profileChanged': { tabId: number };
  /** What the extension did about an application sent in the tab changed (marked, suggested, undone). */
  'event/sentChanged': { tabId: number };
}
export type PageEventType = keyof PageEvents;

/** `content`: a content script in a tab's top frame; `frame`: one in a sub-frame (the autofill script). */
export type SenderKind = 'content' | 'frame' | 'page' | 'worker';

/** Who may send each worker request. */
export const WORKER_REQUEST_SENDERS: Record<WorkerRequestType, SenderKind> = {
  'listing/report': 'content',
  'listing/get': 'page',
  'listing/scan': 'page',
  'listing/update': 'page',
  'settings/get': 'page',
  'settings/save': 'page',
  'settings/language': 'page',
  'settings/forgetToken': 'page',
  'connection/check': 'page',
  'listing/lookup': 'page',
  'listing/save': 'page',
  'listing/markApplied': 'page',
  'listing/extract': 'page',
  'tailoring/start': 'page',
  'tailoring/retry': 'page',
  'tailoring/coverLetter': 'page',
  'tailoring/download': 'page',
  'autofill/status': 'page',
  'autofill/fill': 'page',
  'autofill/undo': 'page',
  'autofill/next': 'page',
  'autofill/save': 'page',
  'autofill/frameUpdate': 'frame',
  'autofill/barAction': 'frame',
  'settings/colorScheme': 'page',
  'profile/get': 'page',
  'profile/read': 'page',
  'profile/clear': 'page',
  'profile/send': 'page',
  'sent/signal': 'frame',
  'sent/submit': 'content',
  'sent/confirmed': 'content',
  'sent/status': 'page',
  'sent/undo': 'page',
  'sent/accept': 'page',
  'sent/dismiss': 'page',
  'settings/autoApplied': 'page',
};

/** Whether a sender of this kind may send a request that needs `required` (`frame`: any frame's content script). */
export function senderAllowed(required: SenderKind, kind: SenderKind): boolean {
  return required === kind || (required === 'frame' && kind === 'content');
}

export interface Envelope<T extends string, P> {
  type: T;
  payload: P;
}
export type WorkerMessage = {
  [K in WorkerRequestType]: Envelope<K, WorkerRequests[K]['request']>;
}[WorkerRequestType];
export type ContentMessage = {
  [K in ContentRequestType]: Envelope<K, ContentRequests[K]['request']>;
}[ContentRequestType];
export type AutofillMessage = {
  [K in AutofillRequestType]: Envelope<K, AutofillRequests[K]['request']>;
}[AutofillRequestType];
export type PageEventMessage = { [K in PageEventType]: Envelope<K, PageEvents[K]> }[PageEventType];

export type Reply<T> = { ok: true; data: T } | { ok: false; error: { code: ErrorCode; statusName?: string } };

export class ExtensionError extends Error {
  constructor(
    readonly code: ErrorCode,
    readonly statusName?: string,
  ) {
    super(statusName === undefined ? code : `${code}: ${statusName}`);
    this.name = 'ExtensionError';
  }
}

// ---- validation -----------------------------------------------------------------------------

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function hasOnly(value: Record<string, unknown>, keys: readonly string[]): boolean {
  return Object.keys(value).every((key) => keys.includes(key));
}

function isTabId(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= 0;
}

const isEmpty = (p: Record<string, unknown>): boolean => Object.keys(p).length === 0;
const isScanMode = (value: unknown): value is ScanMode => value === 'auto' || value === 'generic';
const isLanguage = (value: unknown): value is Language =>
  typeof value === 'string' && (LANGUAGES as readonly string[]).includes(value);
export const isColorScheme = (value: unknown): value is ColorSchemeSetting =>
  typeof value === 'string' && (COLOR_SCHEMES as readonly string[]).includes(value);

export const TOKEN_PATTERN = /^cve_[A-Za-z0-9_-]{43}$/;
/** The contract's `Id` (a UUID). */
export const ID_PATTERN = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;
/** The contract's `LanguageTag` (BCP 47). */
export const LANGUAGE_TAG_PATTERN = /^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/;

const isId = (value: unknown): value is string => typeof value === 'string' && ID_PATTERN.test(value);
const isLanguageTag = (value: unknown): value is string =>
  typeof value === 'string' && value.length <= 35 && LANGUAGE_TAG_PATTERN.test(value);
const isTemplateId = (value: unknown): value is CvTemplateId =>
  typeof value === 'string' && (CV_TEMPLATE_IDS as readonly string[]).includes(value);
const isTargetPages = (value: unknown): value is number =>
  typeof value === 'number' && Number.isInteger(value) && value >= 1 && value <= 4;
const isFormat = (value: unknown): value is ExportFormat =>
  typeof value === 'string' && (EXPORT_FORMATS as readonly string[]).includes(value);
const isExportDocument = (value: unknown): value is ExportDocument => value === 'cv' || value === 'cover_letter';
const tabOnly = (p: Record<string, unknown>): boolean => hasOnly(p, ['tabId']) && isTabId(p.tabId);
const tabAndTailoring = (p: Record<string, unknown>): boolean =>
  hasOnly(p, ['tabId', 'tailoringId']) && isTabId(p.tabId) && isId(p.tailoringId);

const RUN_ID_PATTERN = /^[A-Za-z0-9-]{1,64}$/;
const isRunId = (value: unknown): value is string => typeof value === 'string' && RUN_ID_PATTERN.test(value);
const isCount = (value: unknown): value is number => typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= 100_000;
const isText = (value: unknown, max: number): value is string => typeof value === 'string' && value.length <= max;
const isOptionalText = (value: unknown, max: number): boolean => value === undefined || isText(value, max);

function isCounts(value: unknown): value is FillCounts {
  return isRecord(value) && hasOnly(value, ['filled', 'review', 'sensitive', 'missing']) &&
    isCount(value.filled) && isCount(value.review) && isCount(value.sensitive) && isCount(value.missing);
}

const FILL_ACTIONS = new Set(['set', 'select', 'check', 'attach_file', 'skip']);
const FILL_SOURCES = new Set(['profile', 'cv', 'tailored_cv', 'listing', 'answer_library', 'ai_draft', 'none']);
const FIELD_FILL_KEYS = ['key', 'action', 'value', 'optionValue', 'optionValues', 'checked', 'source', 'review', 'sensitive', 'reason', 'fileKind'];

function isFieldFill(value: unknown): value is FieldFill {
  if (!isRecord(value) || !hasOnly(value, FIELD_FILL_KEYS)) return false;
  return (
    typeof value.key === 'string' && value.key.length >= 1 && value.key.length <= FORM_LIMITS.key &&
    typeof value.action === 'string' && FILL_ACTIONS.has(value.action) &&
    isOptionalText(value.value, FORM_LIMITS.answer) &&
    isOptionalText(value.optionValue, FORM_LIMITS.optionText) &&
    (value.optionValues === undefined ||
      (Array.isArray(value.optionValues) && value.optionValues.length <= FORM_LIMITS.options && value.optionValues.every((v) => isText(v, FORM_LIMITS.optionText)))) &&
    (value.checked === undefined || typeof value.checked === 'boolean') &&
    typeof value.source === 'string' && FILL_SOURCES.has(value.source) &&
    typeof value.review === 'boolean' && typeof value.sensitive === 'boolean' &&
    isOptionalText(value.reason, 100) && isOptionalText(value.fileKind, 50)
  );
}

/** A file handed to a frame: at most about 10 MB of bytes. */
const MAX_FILE_BASE64 = 14_000_000;

function isFilePayload(value: unknown): value is FilePayload {
  return isRecord(value) && hasOnly(value, ['kind', 'name', 'type', 'base64']) &&
    isText(value.kind, 50) && isText(value.name, 255) && isText(value.type, 100) && isText(value.base64, MAX_FILE_BASE64);
}

function isBarNote(value: unknown): boolean {
  if (value === null) return true;
  if (!isRecord(value)) return false;
  switch (value.kind) {
    case 'saved':
      return hasOnly(value, ['kind', 'created', 'updated', 'unchanged', 'dropped']) &&
        isCount(value.created) && isCount(value.updated) && isCount(value.unchanged) && isCount(value.dropped);
    case 'nothingToSave':
    case 'saveFailed':
    case 'noneLeft':
      return hasOnly(value, ['kind']);
    default:
      return false;
  }
}

function isBarState(p: Record<string, unknown>): p is Record<string, unknown> & BarState {
  return (
    hasOnly(p, ['runId', 'counts', 'language', 'colorScheme', 'note']) && isRunId(p.runId) && isCounts(p.counts) && isLanguage(p.language) &&
    isColorScheme(p.colorScheme) && isBarNote(p.note)
  );
}

const isBarAction = (value: unknown): value is BarAction => typeof value === 'string' && (BAR_ACTIONS as readonly string[]).includes(value);

type Validator = (payload: Record<string, unknown>) => boolean;

const workerValidators: Record<WorkerRequestType, Validator> = {
  'listing/report': (p) =>
    hasOnly(p, ['capture']) && (p.capture === null || parseListingCapture(p.capture) !== null),
  'listing/get': (p) => hasOnly(p, ['tabId']) && isTabId(p.tabId),
  'listing/scan': (p) => hasOnly(p, ['tabId', 'mode']) && isTabId(p.tabId) && isScanMode(p.mode),
  'listing/update': (p) =>
    hasOnly(p, ['tabId', 'capture']) && isTabId(p.tabId) && parseListingCapture(p.capture) !== null,
  'settings/get': isEmpty,
  'settings/save': (p) =>
    hasOnly(p, ['backendUrl', 'token']) &&
    typeof p.backendUrl === 'string' &&
    p.backendUrl.length <= 2048 &&
    (p.token === undefined || (typeof p.token === 'string' && p.token.length <= 256)),
  'settings/language': (p) => hasOnly(p, ['language']) && (p.language === null || isLanguage(p.language)),
  'settings/forgetToken': isEmpty,
  'connection/check': (p) => hasOnly(p, ['force']) && typeof p.force === 'boolean',
  'listing/lookup': tabOnly,
  'listing/save': tabOnly,
  'listing/markApplied': tabOnly,
  'listing/extract': tabOnly,
  'tailoring/start': (p) =>
    hasOnly(p, ['tabId', 'language', 'templateId', 'targetPages']) &&
    isTabId(p.tabId) &&
    (p.language === null || isLanguageTag(p.language)) &&
    (p.templateId === null || isTemplateId(p.templateId)) &&
    (p.targetPages === null || isTargetPages(p.targetPages)),
  'tailoring/retry': tabAndTailoring,
  'tailoring/coverLetter': tabAndTailoring,
  'tailoring/download': (p) =>
    hasOnly(p, ['tailoringId', 'document', 'format']) && isId(p.tailoringId) && isExportDocument(p.document) && isFormat(p.format),
  'autofill/status': tabOnly,
  'autofill/fill': (p) => hasOnly(p, ['tabId', 'overwrite']) && isTabId(p.tabId) && typeof p.overwrite === 'boolean',
  'autofill/undo': tabOnly,
  'autofill/next': tabOnly,
  'autofill/save': tabOnly,
  'autofill/frameUpdate': (p) => hasOnly(p, ['runId', 'counts', 'attention']) && isRunId(p.runId) && isCounts(p.counts) && isCount(p.attention),
  'autofill/barAction': (p) => hasOnly(p, ['runId', 'action']) && isRunId(p.runId) && isBarAction(p.action),
  'settings/colorScheme': (p) => hasOnly(p, ['colorScheme']) && isColorScheme(p.colorScheme),
  'profile/get': tabOnly,
  'profile/read': tabOnly,
  'profile/clear': tabOnly,
  'profile/send': tabOnly,
  'sent/signal': (p) =>
    hasOnly(p, ['runId', 'kind', 'fieldCount', 'cvAttached']) && isRunId(p.runId) && (p.kind === 'submit' || p.kind === 'click') &&
    isCount(p.fieldCount) && typeof p.cvAttached === 'boolean',
  'sent/submit': (p) =>
    hasOnly(p, ['fieldCount', 'cvAttached', 'referrer']) && isCount(p.fieldCount) && typeof p.cvAttached === 'boolean' &&
    typeof p.referrer === 'string' && p.referrer.length <= 2048 && (p.referrer === '' || isHttpUrl(p.referrer)),
  'sent/confirmed': isEmpty,
  'sent/status': tabOnly,
  'sent/undo': tabOnly,
  'sent/accept': tabOnly,
  'sent/dismiss': tabOnly,
  'settings/autoApplied': (p) => hasOnly(p, ['enabled']) && typeof p.enabled === 'boolean',
};

const autofillValidators: Record<AutofillRequestType, Validator> = {
  'autofill/scan': (p) => hasOnly(p, ['overwrite']) && typeof p.overwrite === 'boolean',
  'autofill/apply': (p) =>
    hasOnly(p, ['runId', 'fills', 'files', 'overwrite']) &&
    isRunId(p.runId) &&
    Array.isArray(p.fills) && p.fills.length <= FORM_LIMITS.fields && p.fills.every(isFieldFill) &&
    Array.isArray(p.files) && p.files.length <= 4 && p.files.every(isFilePayload) &&
    typeof p.overwrite === 'boolean',
  'autofill/undo': (p) => hasOnly(p, ['runId']) && isRunId(p.runId),
  'autofill/focus': (p) => hasOnly(p, ['runId', 'index']) && isRunId(p.runId) && isCount(p.index),
  'autofill/collect': (p) => hasOnly(p, ['runId']) && isRunId(p.runId),
  'autofill/bar': isBarState,
  'autofill/clear': isEmpty,
  'autofill/ping': (p) => hasOnly(p, ['runId']) && isRunId(p.runId),
};

const contentValidators: Record<ContentRequestType, Validator> = {
  'content/scan': (p) => hasOnly(p, ['mode']) && isScanMode(p.mode),
  'content/ping': isEmpty,
  'content/pageText': isEmpty,
  'content/profilePage': isEmpty,
  'content/readProfile': isEmpty,
  'content/sentWatch': (p) => hasOnly(p, ['confirm']) && typeof p.confirm === 'boolean',
};

const pageEventValidators: Record<PageEventType, Validator> = {
  'event/listingChanged': (p) => hasOnly(p, ['tabId']) && isTabId(p.tabId),
  'event/settingsChanged': isEmpty,
  'event/tailoringChanged': (p) => hasOnly(p, ['listingId', 'tailoringId']) && isId(p.listingId) && isId(p.tailoringId),
  'event/autofillChanged': (p) => hasOnly(p, ['tabId']) && isTabId(p.tabId),
  'event/profileChanged': (p) => hasOnly(p, ['tabId']) && isTabId(p.tabId),
  'event/sentChanged': (p) => hasOnly(p, ['tabId']) && isTabId(p.tabId),
};

function isValid(raw: unknown, table: Record<string, Validator>): boolean {
  if (!isRecord(raw) || !hasOnly(raw, ['type', 'payload'])) return false;
  const { type, payload } = raw;
  if (typeof type !== 'string' || !Object.hasOwn(table, type) || !isRecord(payload)) return false;
  return table[type]?.(payload) === true;
}

/** A message for the service worker, or null when it is not one of ours or is malformed. */
export function validateWorkerMessage(raw: unknown): WorkerMessage | null {
  return isValid(raw, workerValidators) ? (raw as WorkerMessage) : null;
}
export function validateContentMessage(raw: unknown): ContentMessage | null {
  return isValid(raw, contentValidators) ? (raw as ContentMessage) : null;
}
export function validateAutofillMessage(raw: unknown): AutofillMessage | null {
  return isValid(raw, autofillValidators) ? (raw as AutofillMessage) : null;
}
/**
 * Whether a message names a type of the given family (`content/`, `autofill/`): two scripts of
 * this extension may listen in the same frame, and each answers only its own family, so the
 * other's answer is not cut short by an "invalid message".
 */
export function isMessageOf(raw: unknown, prefix: 'content/' | 'autofill/'): boolean {
  return isRecord(raw) && typeof raw.type === 'string' && raw.type.startsWith(prefix);
}
export function validatePageEvent(raw: unknown): PageEventMessage | null {
  return isValid(raw, pageEventValidators) ? (raw as PageEventMessage) : null;
}

/**
 * What kind of context sent a message, or null for anything that is not this extension (another
 * extension, a web page, a content script on a page that is not http(s)). A content script in a
 * sub-frame is a `frame`: only the autofill script runs there.
 */
export function senderKind(sender: chrome.runtime.MessageSender, extensionId: string, extensionOrigin: string): SenderKind | null {
  if (sender.id !== extensionId) return null;
  const url = sender.url ?? '';
  if (url.startsWith(extensionOrigin)) {
    return url === `${extensionOrigin}service-worker.js` && sender.tab === undefined ? 'worker' : 'page';
  }
  if (sender.tab?.id === undefined || !isHttpUrl(url)) return null;
  if (sender.frameId === 0) return 'content';
  return typeof sender.frameId === 'number' && sender.frameId > 0 ? 'frame' : null;
}

/** Whether a message came from this extension's service worker (what pages and content scripts accept). */
export function isFromWorker(sender: chrome.runtime.MessageSender, extensionId: string, extensionOrigin: string): boolean {
  return senderKind(sender, extensionId, extensionOrigin) === 'worker';
}

// ---- sending ---------------------------------------------------------------------------------

function isReply(value: unknown): value is Reply<unknown> {
  if (!isRecord(value) || typeof value.ok !== 'boolean') return false;
  if (value.ok) return 'data' in value;
  return isRecord(value.error) && (ERROR_CODES as readonly unknown[]).includes(value.error.code);
}

function unwrap(reply: unknown): unknown {
  if (!isReply(reply)) throw new ExtensionError('internal');
  if (!reply.ok) throw new ExtensionError(reply.error.code, reply.error.statusName);
  return reply.data;
}

/** Sends a request to the service worker and returns its answer, or throws ExtensionError. */
export async function callWorker<K extends WorkerRequestType>(
  type: K,
  payload: WorkerRequests[K]['request'],
): Promise<WorkerRequests[K]['response']> {
  const reply: unknown = await chrome.runtime.sendMessage({ type, payload });
  return unwrap(reply) as WorkerRequests[K]['response'];
}

/** Sends a request to the content script of one tab (top frame, or one exact document). */
export async function callContent<K extends ContentRequestType>(
  tabId: number,
  type: K,
  payload: ContentRequests[K]['request'],
  documentId?: string,
): Promise<ContentRequests[K]['response']> {
  const options = documentId === undefined ? { frameId: 0 } : { documentId };
  const reply: unknown = await chrome.tabs.sendMessage(tabId, { type, payload }, options);
  return unwrap(reply) as ContentRequests[K]['response'];
}

/** Sends a request to the autofill script of one document (frame) of a tab. */
export async function callAutofill<K extends AutofillRequestType>(
  tabId: number,
  documentId: string,
  type: K,
  payload: AutofillRequests[K]['request'],
): Promise<AutofillRequests[K]['response']> {
  const reply: unknown = await chrome.tabs.sendMessage(tabId, { type, payload }, { documentId });
  return unwrap(reply) as AutofillRequests[K]['response'];
}

/**
 * Tells open extension pages that something changed; nobody listening is fine. Returns the first
 * answer a page gave (undefined when none answered).
 */
export async function broadcast<K extends PageEventType>(type: K, payload: PageEvents[K]): Promise<unknown> {
  try {
    return await chrome.runtime.sendMessage({ type, payload });
  } catch {
    // No page is open.
    return undefined;
  }
}

export function ok<T>(data: T): Reply<T> {
  return { ok: true, data };
}

export function fail(code: ErrorCode, statusName?: string): Reply<never> {
  return statusName === undefined ? { ok: false, error: { code } } : { ok: false, error: { code, statusName } };
}
