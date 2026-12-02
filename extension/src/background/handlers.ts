// The service worker's message handlers. dispatch() validates the message and its sender, then
// runs the handler for its type; every answer is a Reply. No answer ever carries the token.
import { isHttpUrl, LISTING_LIMITS, parseListingCapture, type ListingCapture } from '../shared/listing';
import {
  broadcast,
  callContent,
  ExtensionError,
  fail,
  LANGUAGE_TAG_PATTERN,
  ok,
  senderKind,
  senderAllowed,
  TOKEN_PATTERN,
  validateWorkerMessage,
  WORKER_REQUEST_SENDERS,
  type ConnectionStatus,
  type PageText,
  type RemoteListing,
  type Reply,
  type ScanMode,
  type SettingsView,
  type TabListing,
  type TailoringView,
  type WorkerRequests,
  type WorkerRequestType,
} from '../shared/messages';
import { normaliseBackendUrl } from '../shared/settings';
import { checkConnection, requireBackend, type Backend } from './api';
import { autofillView, barAction, fillTab, forgetTab, frameUpdated, nextField, rememberListing, saveAnswers, undoFill } from './autofill';
import { deservesBadge, setBadge } from './badge';
import { askContent } from './content';
import { downloadExport } from './download';
import { follow } from './jobs';
import { clearProfile, profileView, readProfileTab, sendProfile } from './profile';
import { acceptSent, contentConfirmed, contentSubmit, dismissSent, forgetSentTab, frameSignal, noteListing, sentView, undoSent } from './sent';
import {
  aiConfigured,
  createCoverLetter,
  createTailoring,
  extractListing,
  getTailoring,
  isInFlight,
  isStatus,
  latestTailoring,
  lookupListing,
  markApplied,
  matchPreview,
  retryTailoring,
  saveListing,
} from './remote';
import {
  forgetToken,
  readAiStatus,
  readConfig,
  readConnection,
  readTab,
  removeTab,
  writeAiStatus,
  writeAutoApplied,
  writeBackend,
  writeColorScheme,
  writeConnection,
  writeLanguage,
  writeTab,
  type TabEntry,
} from './storage';

/** How long a connection check is reused by the panel's footer. */
const CONNECTION_CACHE_MS = 60_000;
/** How long GET /api/v1/info's ai_configured is reused. */
const AI_STATUS_CACHE_MS = 60_000;
/** While a long backend call runs, an extension API call this often keeps the worker awake. */
const KEEP_ALIVE_MS = 20_000;

interface Context {
  /** The tab of a content script sender. */
  tabId?: number;
  /** The document of a content script sender. */
  documentId?: string;
  senderUrl: string;
}

type Handlers = {
  [K in WorkerRequestType]: (payload: WorkerRequests[K]['request'], ctx: Context) => Promise<WorkerRequests[K]['response']>;
};

async function settingsView(): Promise<SettingsView> {
  const config = await readConfig();
  return { backendUrl: config.backendUrl, paired: config.token !== undefined, language: config.language, colorScheme: config.colorScheme, autoApplied: config.autoApplied };
}

async function tabListing(tabId: number): Promise<TabListing> {
  const entry = await readTab(tabId);
  return { tabId, capture: entry?.capture ?? null, edited: entry?.edited ?? false };
}

async function store(tabId: number, capture: ListingCapture | null, edited: boolean, documentId?: string): Promise<void> {
  if (capture === null) await removeTab(tabId);
  else await writeTab(tabId, { capture, edited, stored_at: Date.now(), ...(documentId === undefined ? {} : { documentId }) });
  // A listing the tab shows: an application sent on the pages that follow is for it (A-09).
  if (capture !== null) await noteListing(tabId, capture).catch(() => undefined);
  await setBadge(tabId, deservesBadge(capture));
  await broadcast('event/listingChanged', { tabId });
}

/**
 * Whether the tab still shows the document the listing came from. A new document (navigation,
 * reload into another page) answers from another document or not at all; an iframe loading
 * later changes nothing.
 */
async function isCurrent(tabId: number, entry: TabEntry): Promise<boolean> {
  try {
    const { url } = await callContent(tabId, 'content/ping', {}, entry.documentId);
    return entry.documentId !== undefined || url === entry.capture.url;
  } catch {
    return false;
  }
}

/** Drops a tab's listing (and badge) when its document is gone. */
export async function verifyTab(tabId: number): Promise<void> {
  const entry = await readTab(tabId);
  if (entry === undefined || (await isCurrent(tabId, entry))) return;
  await store(tabId, null, false);
}

function sameOrigin(a: string, b: string): boolean {
  try {
    return new URL(a).origin === new URL(b).origin;
  } catch {
    return false;
  }
}

async function scanTab(tabId: number, mode: ScanMode): Promise<ListingCapture | null> {
  return (await askContent(tabId, 'content/scan', { mode })).capture;
}

/** The page's text from the content script, checked like any other message from a page. */
async function pageTextOf(tabId: number): Promise<PageText> {
  const raw: unknown = await askContent(tabId, 'content/pageText', {});
  const page = raw as Partial<Record<keyof PageText, unknown>> | null;
  const url = page?.url;
  if (typeof url !== 'string' || url.length > LISTING_LIMITS.url || !isHttpUrl(url)) throw new ExtensionError('tab_unavailable');
  const text = typeof page?.text === 'string' ? page.text.slice(0, LISTING_LIMITS.description) : '';
  const title = typeof page?.title === 'string' ? page.title.slice(0, LISTING_LIMITS.field) : '';
  const lang = typeof page?.lang === 'string' && page.lang.length <= 35 && LANGUAGE_TAG_PATTERN.test(page.lang) ? page.lang : '';
  return { url, title, text, lang };
}

/** Runs a long backend call while keeping the worker awake (an extension API call resets its idle timer). */
async function keepingAwake<T>(work: Promise<T>): Promise<T> {
  const interval = setInterval(() => {
    void chrome.runtime.getPlatformInfo().catch(() => undefined);
  }, KEEP_ALIVE_MS);
  try {
    return await work;
  } finally {
    clearInterval(interval);
  }
}

async function requireTab(tabId: number): Promise<TabEntry> {
  const entry = await readTab(tabId);
  if (entry === undefined) throw new ExtensionError('no_listing');
  return entry;
}

/** GET /api/v1/info's ai_configured, reused for a minute; null when it cannot be asked. */
async function aiStatus(backend: Backend): Promise<boolean | null> {
  const cached = await readAiStatus();
  if (cached?.backendUrl === backend.backendUrl && Date.now() - cached.checked_at < AI_STATUS_CACHE_MS) return cached.configured;
  try {
    const configured = await aiConfigured(backend);
    await writeAiStatus({ backendUrl: backend.backendUrl, configured, checked_at: Date.now() });
    return configured;
  } catch {
    return null;
  }
}

/** Keeps following a tailoring (or its letter) that is still being written, e.g. one started in the web app. */
async function followIfRunning(backend: Backend, tailoring: TailoringView, capture: ListingCapture): Promise<void> {
  const common = { tailoringId: tailoring.id, listingId: tailoring.listingId, backendUrl: backend.backendUrl, title: capture.title ?? '', company: capture.company ?? '' };
  if (isInFlight(tailoring.status)) await follow({ ...common, target: 'cv', status: tailoring.status });
  else if (tailoring.coverLetter !== null && isInFlight(tailoring.coverLetter.status)) {
    await follow({ ...common, target: 'cover_letter', status: tailoring.coverLetter.status });
  }
}

/** Everything the panel's tracker and CV section show for one tab. */
async function remoteListing(tabId: number): Promise<RemoteListing> {
  const config = await readConfig();
  const view: RemoteListing = {
    paired: config.token !== undefined,
    backendUrl: config.backendUrl,
    aiConfigured: null,
    listing: null,
    tailoring: null,
    matchPreview: null,
    matchPreviewError: null,
  };
  if (!view.paired) return view;
  const backend = await requireBackend();
  view.aiConfigured = await aiStatus(backend);
  const entry = await readTab(tabId);
  if (entry === undefined) return view;
  view.listing = await lookupListing(backend, entry.capture);
  if (view.listing === null) return view;
  // A fill on this page, or on the application page the owner goes to next, is for this listing.
  await rememberListing(tabId, { id: view.listing.id, title: entry.capture.title ?? '', company: entry.capture.company ?? '' }, entry.capture);
  view.tailoring = await latestTailoring(backend, view.listing.id);
  if (view.tailoring !== null) await followIfRunning(backend, view.tailoring, entry.capture);
  // Without AI the keyword match is what the extension can offer (no AI needed for it).
  if (view.aiConfigured === false && view.tailoring?.status !== 'ready') {
    try {
      view.matchPreview = await matchPreview(backend, view.listing.id);
    } catch (error) {
      if (!(error instanceof ExtensionError) || error.code !== 'api') throw error;
      view.matchPreviewError = error.statusName ?? null;
    }
  }
  return view;
}

async function connectionStatus(force: boolean): Promise<ConnectionStatus> {
  const config = await readConfig();
  if (config.token === undefined) return { state: 'not_paired', backendUrl: config.backendUrl };
  const cached = await readConnection();
  if (!force && cached?.status.backendUrl === config.backendUrl && Date.now() - cached.checked_at < CONNECTION_CACHE_MS) {
    return cached.status;
  }
  const status = await checkConnection(config.backendUrl, config.token);
  await writeConnection({ status, checked_at: Date.now() });
  return status;
}

export const handlers: Handlers = {
  async 'listing/report'({ capture: raw }, ctx) {
    if (ctx.tabId === undefined) throw new ExtensionError('forbidden_sender');
    const capture = raw === null ? null : parseListingCapture(raw);
    if (capture !== null && !sameOrigin(capture.url, ctx.senderUrl)) throw new ExtensionError('forbidden_sender');
    const existing = await readTab(ctx.tabId);
    // The user's corrections win over automatic rescans of the same page.
    if (existing?.edited === true && (capture === null || existing.capture.url === capture.url) && existing.capture.url === ctx.senderUrl) {
      return { stored: false };
    }
    await store(ctx.tabId, capture, false, ctx.documentId);
    return { stored: true };
  },

  async 'listing/get'({ tabId }) {
    await verifyTab(tabId);
    return tabListing(tabId);
  },

  async 'listing/scan'({ tabId, mode }) {
    const capture = await scanTab(tabId, mode);
    await store(tabId, capture === null ? null : parseListingCapture(capture), false);
    return tabListing(tabId);
  },

  async 'listing/update'({ tabId, capture: raw }) {
    const capture = parseListingCapture(raw);
    if (capture === null) throw new ExtensionError('invalid_message');
    await store(tabId, capture, true);
    return tabListing(tabId);
  },

  async 'settings/get'() {
    return settingsView();
  },

  async 'settings/save'({ backendUrl: input, token }) {
    const backendUrl = normaliseBackendUrl(input);
    if (backendUrl === null) throw new ExtensionError('invalid_backend_url');
    if (token !== undefined && !TOKEN_PATTERN.test(token.trim())) throw new ExtensionError('invalid_token');
    const current = await readConfig();
    // A token belongs to the backend it was made on: a new address without a new token drops it,
    // so it is never sent to another host.
    const nextToken = token !== undefined ? token.trim() : current.backendUrl === backendUrl ? current.token : undefined;
    await writeBackend(backendUrl, nextToken);
    await writeConnection(undefined);
    await broadcast('event/settingsChanged', {});
    return settingsView();
  },

  async 'settings/language'({ language }) {
    await writeLanguage(language);
    await broadcast('event/settingsChanged', {});
    return settingsView();
  },

  async 'settings/forgetToken'() {
    await forgetToken();
    await writeConnection(undefined);
    await broadcast('event/settingsChanged', {});
    return settingsView();
  },

  async 'settings/colorScheme'({ colorScheme }) {
    await writeColorScheme(colorScheme);
    await broadcast('event/settingsChanged', {});
    return settingsView();
  },

  async 'connection/check'({ force }) {
    return connectionStatus(force);
  },

  async 'listing/lookup'({ tabId }) {
    return remoteListing(tabId);
  },

  async 'listing/save'({ tabId }) {
    const backend = await requireBackend();
    const entry = await requireTab(tabId);
    await saveListing(backend, entry.capture);
    return remoteListing(tabId);
  },

  async 'listing/markApplied'({ tabId }) {
    const backend = await requireBackend();
    const entry = await requireTab(tabId);
    const listing = (await lookupListing(backend, entry.capture)) ?? (await saveListing(backend, entry.capture));
    if (listing.status !== 'applied') await markApplied(backend, listing.id);
    return remoteListing(tabId);
  },

  async 'listing/extract'({ tabId }) {
    const backend = await requireBackend();
    const page = await pageTextOf(tabId);
    if (page.text.trim() === '') throw new ExtensionError('page_empty');
    const entry = await readTab(tabId);
    // What the detector found on this very page helps the AI; another page's capture does not.
    const partial = entry?.capture.url === page.url ? entry.capture : undefined;
    const result = await keepingAwake(extractListing(backend, { url: page.url, title: page.title, text: page.text, lang: page.lang, partial }));
    const capture = parseListingCapture(result.listing);
    if (capture === null) throw new ExtensionError('internal');
    return { capture, dropped: result.dropped.total, droppedFields: result.dropped.fields };
  },

  async 'tailoring/start'({ tabId, language, templateId, targetPages }) {
    const backend = await requireBackend();
    const entry = await requireTab(tabId);
    // Save (or merge) first: the tailoring reads the listing from the backend.
    const listing = await saveListing(backend, entry.capture);
    try {
      const tailoring = await createTailoring(backend, listing.id, language, templateId, targetPages);
      await writeAiStatus({ backendUrl: backend.backendUrl, configured: true, checked_at: Date.now() });
      await followIfRunning(backend, tailoring, entry.capture);
    } catch (error) {
      if (!isStatus(error, 'AI_NOT_CONFIGURED')) throw error;
      // Nothing was started; the answer carries the keyword match instead.
      await writeAiStatus({ backendUrl: backend.backendUrl, configured: false, checked_at: Date.now() });
    }
    return remoteListing(tabId);
  },

  async 'tailoring/retry'({ tabId, tailoringId }) {
    const backend = await requireBackend();
    const entry = await requireTab(tabId);
    await followIfRunning(backend, await retryTailoring(backend, tailoringId), entry.capture);
    return remoteListing(tabId);
  },

  async 'tailoring/coverLetter'({ tabId, tailoringId }) {
    const backend = await requireBackend();
    const entry = await requireTab(tabId);
    await createCoverLetter(backend, tailoringId);
    await followIfRunning(backend, await getTailoring(backend, tailoringId), entry.capture);
    return remoteListing(tabId);
  },

  async 'tailoring/download'({ tailoringId, document, format }) {
    return keepingAwake(downloadExport(tailoringId, document, format));
  },

  async 'autofill/status'({ tabId }) {
    return autofillView(tabId);
  },

  async 'autofill/fill'({ tabId, overwrite }) {
    return fillTab(tabId, overwrite);
  },

  async 'autofill/undo'({ tabId }) {
    return undoFill(tabId);
  },

  async 'autofill/next'({ tabId }) {
    return nextField(tabId);
  },

  async 'autofill/save'({ tabId }) {
    return saveAnswers(tabId);
  },

  async 'autofill/frameUpdate'({ runId, counts, attention }, ctx) {
    if (ctx.tabId === undefined) throw new ExtensionError('forbidden_sender');
    return frameUpdated(ctx.tabId, ctx.documentId, runId, counts, attention);
  },

  async 'autofill/barAction'({ runId, action }, ctx) {
    if (ctx.tabId === undefined) throw new ExtensionError('forbidden_sender');
    return barAction(ctx.tabId, runId, action);
  },

  async 'profile/get'({ tabId }) {
    return profileView(tabId);
  },

  async 'profile/read'({ tabId }) {
    return readProfileTab(tabId);
  },

  async 'profile/clear'({ tabId }) {
    return clearProfile(tabId);
  },

  async 'profile/send'({ tabId }) {
    return sendProfile(tabId);
  },

  async 'sent/signal'(payload, ctx) {
    if (ctx.tabId === undefined) throw new ExtensionError('forbidden_sender');
    return frameSignal(ctx.tabId, ctx.documentId, payload);
  },

  async 'sent/submit'({ referrer }, ctx) {
    if (ctx.tabId === undefined) throw new ExtensionError('forbidden_sender');
    return contentSubmit(ctx.tabId, ctx.senderUrl, referrer);
  },

  async 'sent/confirmed'(_payload, ctx) {
    if (ctx.tabId === undefined) throw new ExtensionError('forbidden_sender');
    return contentConfirmed(ctx.tabId, ctx.senderUrl);
  },

  async 'sent/status'({ tabId }) {
    return sentView(tabId);
  },

  async 'sent/undo'({ tabId }) {
    return undoSent(tabId);
  },

  async 'sent/accept'({ tabId }) {
    return acceptSent(tabId);
  },

  async 'sent/dismiss'({ tabId }) {
    return dismissSent(tabId);
  },

  async 'settings/autoApplied'({ enabled }) {
    await writeAutoApplied(enabled);
    await broadcast('event/settingsChanged', {});
    return settingsView();
  },
};

/** Validates and answers one message. Never throws. */
export async function dispatch(raw: unknown, sender: chrome.runtime.MessageSender): Promise<Reply<unknown>> {
  const kind = senderKind(sender, chrome.runtime.id, chrome.runtime.getURL(''));
  if (kind === null) return fail('forbidden_sender');
  const message = validateWorkerMessage(raw);
  if (message === null) return fail('invalid_message');
  if (!senderAllowed(WORKER_REQUEST_SENDERS[message.type], kind)) return fail('forbidden_sender');
  const ctx: Context = { senderUrl: sender.url ?? '' };
  const fromPage = kind === 'content' || kind === 'frame';
  if (fromPage && sender.tab?.id !== undefined) ctx.tabId = sender.tab.id;
  if (fromPage && sender.documentId !== undefined) ctx.documentId = sender.documentId;
  try {
    const handler = handlers[message.type] as (payload: unknown, ctx: Context) => Promise<unknown>;
    return ok(await handler(message.payload, ctx));
  } catch (error) {
    if (error instanceof ExtensionError) return fail(error.code, error.statusName);
    return fail('internal');
  }
}


export async function onTabRemoved(tabId: number): Promise<void> {
  await removeTab(tabId);
  await forgetTab(tabId);
  await forgetSentTab(tabId);
}
