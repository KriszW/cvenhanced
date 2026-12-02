// Adding sent applications to the tracker (A-09). The owner sends an application (never the
// extension: D-15); the page scripts tell the worker what they saw, counts only:
// - the autofill script, in the frames of a form it filled: `sent/signal` (a trusted submit, or a
//   press of the send button);
// - the content script (top frame, on pages that may hold an application): `sent/submit` (a form
//   that looks like an application form was sent) and `sent/confirmed` (the page confirms it);
// and on every page load in a tab that may hold an application the worker asks the content script
// (`content/sentWatch`). sentMachine.ts decides; this file marks the listing as applied (saving it
// first when needed: the tab's capture, else one made of the application page alone), or asks "Did
// you just apply?", notifies with Undo / Open tracker, and keeps what the panel shows. Nothing of a
// form's contents is sent anywhere: only the listing capture and the status change.
import { LISTING_LIMITS, type ListingCapture } from '../shared/listing';
import { pageAddress } from '../shared/autofill';
import { broadcast, callContent, ExtensionError, type ContentRequests, type SentOutcomeView, type SentView } from '../shared/messages';
import { requireBackend, type Backend } from './api';
import { rememberedFor } from './autofill';
import { deservesBadge } from './badge';
import { workerText } from './i18n';
import { changeStatus, getListing, isStatus, lookupByUrl, lookupListing, saveListing } from './remote';
import {
  CLICK_WINDOW_MS,
  CONFIRM_WINDOW_MS,
  CONTEXT_MS,
  decide,
  emptyTab,
  handledRecently,
  outcomeShown,
  pruneRecent,
  type Decision,
  type KnownListing,
  type MarkedOutcome,
  type SentPage,
  type SentTab,
  type Signal,
  type SuggestedOutcome,
} from './sentMachine';
import { readAutofill, readConfig, readRemembered, readSentRecent, readSentTab, readTab, writeSentRecent, writeSentTab } from './storage';

/** Notification ids: `sent:<tabId>:<n>`; their buttons undo, open the tracker, accept or dismiss. */
const NOTIFICATION_PREFIX = 'sent:';
/** How often the content script of a page that just loaded is asked, and how long apart. */
const WATCH_TRIES = 4;
const WATCH_RETRY_MS = 400;

// Every change of a tab's state runs one after the other: two signals of one send (the autofill
// script's and the content script's) never both mark the listing.
let queue: Promise<unknown> = Promise.resolve();

function serial<T>(work: () => Promise<T>): Promise<T> {
  const next = queue.then(work);
  queue = next.catch(() => undefined);
  return next;
}

async function readState(tabId: number): Promise<SentTab> {
  return (await readSentTab<SentTab>(tabId)) ?? emptyTab();
}

async function writeState(tabId: number, tab: SentTab): Promise<void> {
  await writeSentTab(tabId, { ...tab, updatedAt: Date.now() });
}

async function changed(tabId: number): Promise<void> {
  await broadcast('event/sentChanged', { tabId });
}

function originOf(url: string | undefined): string | null {
  if (url === undefined) return null;
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? parsed.origin : null;
  } catch {
    return null;
  }
}

const samePage = (a: string, b: string): boolean => {
  const left = pageAddress(a);
  return left !== null && left === pageAddress(b);
};

// ---- the listing a page belongs to ------------------------------------------------------------

/** A tab showed a listing (detected above the badge's threshold, or the owner's edit): pages that follow may be its application. */
export async function noteListing(tabId: number, capture: ListingCapture): Promise<void> {
  if (!deservesBadge(capture)) return;
  const origins = [capture.url, capture.canonical_url, capture.apply_url].flatMap((u) => originOf(u) ?? []);
  await serial(async () => {
    const tab = await readState(tabId);
    await writeState(tabId, { ...tab, trail: { capture, origins: [...new Set(origins)], at: Date.now(), inherited: false } });
  });
}

/** A tab opened from another one (an "Apply" link in a new tab) takes over the listing that tab showed. */
export async function inheritSent(tabId: number, openerTabId: number | undefined): Promise<void> {
  if (openerTabId === undefined) return;
  await serial(async () => {
    const opener = await readState(openerTabId);
    if (opener.trail === null || Date.now() - opener.trail.at >= CONTEXT_MS) return;
    const tab = await readState(tabId);
    await writeState(tabId, { ...tab, trail: { ...opener.trail, inherited: true } });
  });
}

/** A closed tab: its listing and a waiting send go; the outcome stays for its notification's buttons. */
export async function forgetSentTab(tabId: number): Promise<void> {
  await serial(async () => {
    const tab = await readSentTab<SentTab>(tabId);
    if (tab !== undefined) await writeState(tabId, { ...tab, trail: null, pending: null });
  });
}

/**
 * The listing the tab knows for a page, in the order the autofill uses: the tab's detected listing
 * of this very page; the saved listing the panel showed in this tab (or its opener) when the page
 * is on its sites; the last listing page the tab showed when the page is on its sites.
 */
export async function knownListingFor(tabId: number, pageUrl: string): Promise<KnownListing | null> {
  const entry = await readTab(tabId);
  if (entry !== undefined && samePage(entry.capture.url, pageUrl)) return { kind: 'capture', capture: entry.capture };
  const remembered = await rememberedFor(tabId, pageUrl);
  if (remembered !== null) return { kind: 'saved', listing: remembered };
  const { trail } = await readState(tabId);
  const origin = originOf(pageUrl);
  if (trail !== null && Date.now() - trail.at < CONTEXT_MS && (trail.inherited || (origin !== null && trail.origins.includes(origin)))) {
    return { kind: 'capture', capture: trail.capture };
  }
  return null;
}

// ---- what the backend knows -------------------------------------------------------------------

interface Target {
  id: string | null;
  status: string | null;
  title: string;
  company: string;
  /** What to save when the listing is not saved yet. */
  capture: ListingCapture | null;
  minimal: boolean;
  /** The keys a second signal for this listing is recognised by. */
  keys: string[];
}

/**
 * A listing made of the application page alone (no listing known, the extension filled the form):
 * its title and address, the address as the place to apply; no text, confidence 0, for the owner
 * to complete (the web app asks them to).
 */
export function minimalCapture(page: SentPage, now: Date): ListingCapture | null {
  const url = pageAddress(page.url);
  if (url === null) return null;
  const capture: ListingCapture = {
    url,
    source: 'generic',
    detection: 'heuristic',
    description_text: '',
    requirements: [],
    nice_to_have: [],
    responsibilities: [],
    benefits: [],
    extra_info: [],
    apply_url: url,
    confidence: 0,
    captured_at: now.toISOString(),
  };
  const title = page.title.replace(/\s+/g, ' ').trim().slice(0, LISTING_LIMITS.field);
  if (title !== '') capture.title = title;
  return capture;
}

function keysOf(capture: ListingCapture): string[] {
  return [capture.canonical_url, capture.url].flatMap((u) => {
    const address = u === undefined ? null : pageAddress(u);
    return address === null ? [] : [`page:${address}`];
  });
}

async function targetOf(backend: Backend, listing: KnownListing | null, page: SentPage): Promise<Target | null> {
  if (listing?.kind === 'saved') {
    const found = await getListing(backend, listing.listing.id);
    if (found !== null) {
      return { id: found.id, status: found.status, title: found.title, company: found.company, capture: null, minimal: false, keys: [found.id] };
    }
    // The listing was deleted since: the page alone, as for an unknown listing.
  }
  const capture = listing?.kind === 'capture' ? listing.capture : minimalCapture(page, new Date());
  if (capture === null) return null;
  const minimal = listing?.kind !== 'capture';
  const saved = await lookupListing(backend, capture);
  const keys = keysOf(capture);
  const title = capture.title ?? '';
  const company = capture.company ?? '';
  if (saved === null) return { id: null, status: null, title, company, capture, minimal, keys };
  return { id: saved.id, status: saved.status, title, company, capture: null, minimal, keys: [saved.id, ...keys] };
}

async function remember(keys: string[], prefix = ''): Promise<void> {
  const now = Date.now();
  const recent = pruneRecent(await readSentRecent(), now);
  for (const key of keys) recent[`${prefix}${key}`] = now;
  await writeSentRecent(recent);
}

async function handledBefore(keys: string[], prefixes: string[]): Promise<boolean> {
  const recent = await readSentRecent();
  const now = Date.now();
  return keys.some((key) => prefixes.some((prefix) => handledRecently(recent, `${prefix}${key}`, now)));
}

// ---- notifications ----------------------------------------------------------------------------

function listingText(t: Awaited<ReturnType<typeof workerText>>, title: string, company: string): string {
  if (title === '') return t('notifications.untitled');
  return company === '' ? title : t('notifications.listingAtCompany', { title, company });
}

async function clearNotification(id: string | null): Promise<void> {
  if (id === null) return;
  try {
    await chrome.notifications.clear(id);
  } catch {
    // Gone already.
  }
}

async function notify(tabId: number, outcome: MarkedOutcome | SuggestedOutcome): Promise<string | null> {
  const id = `${NOTIFICATION_PREFIX}${String(tabId)}:${String(Date.now())}`;
  try {
    const t = await workerText();
    const listing = listingText(t, outcome.title, outcome.company);
    const options: chrome.notifications.NotificationCreateOptions =
      outcome.kind === 'marked'
        ? {
            type: 'basic',
            iconUrl: chrome.runtime.getURL('icons/icon-128.png'),
            title: t('notifications.sentMarkedTitle', { listing }),
            message: t(outcome.minimal ? 'notifications.sentMarkedMinimalHint' : 'notifications.sentMarkedHint'),
            buttons: [{ title: t('notifications.sentUndo') }, { title: t('notifications.sentOpenTracker') }],
            priority: 0,
          }
        : {
            type: 'basic',
            iconUrl: chrome.runtime.getURL('icons/icon-128.png'),
            title: t('notifications.sentSuggestTitle'),
            message: listing,
            contextMessage: t('notifications.sentSuggestHint'),
            buttons: [{ title: t('notifications.sentMarkApplied') }, { title: t('notifications.sentNotNow') }],
            priority: 0,
          };
    await chrome.notifications.create(id, options);
    return id;
  } catch {
    // Notifications are off for the browser: the panel shows it the next time it is opened.
    return null;
  }
}

// ---- marking, asking, undoing -----------------------------------------------------------------

type Origin = 'extension_auto' | 'extension_manual';

/**
 * Marks the listing as applied at the time it was sent, saving it first when needed. A listing
 * applied already (or further on) is left alone, and so is one the extension marked within a day
 * (also when the owner undid it). `force`: the owner's own click (an accepted suggestion).
 */
async function mark(tabId: number, listing: KnownListing | null, page: SentPage, sentAt: number, origin: Origin, force: boolean): Promise<boolean> {
  const backend = await requireBackend();
  const target = await targetOf(backend, listing, page);
  if (target === null) return false;
  if (!force && (await handledBefore(target.keys, ['']))) return false;
  if (target.status !== null && target.status !== 'saved') {
    await remember(target.keys);
    return false;
  }
  let id = target.id;
  if (id === null) {
    if (target.capture === null) return false;
    const saved = await saveListing(backend, target.capture);
    id = saved.id;
    // Saved before under another address of the page, and moved on since.
    if (saved.status !== 'saved') {
      await remember([id, ...target.keys]);
      return false;
    }
  }
  const at = new Date(Math.min(sentAt, Date.now())).toISOString();
  await changeStatus(backend, id, { status: 'applied', at, origin });
  await remember([id, ...target.keys]);

  const tab = await readState(tabId);
  await clearNotification(tab.outcome?.notificationId ?? null);
  const outcome: MarkedOutcome = {
    kind: 'marked',
    listingId: id,
    title: target.title,
    company: target.company,
    appliedAt: at,
    auto: origin === 'extension_auto',
    minimal: target.minimal,
    undone: false,
    previous: 'saved',
    notificationId: null,
    at: Date.now(),
  };
  if (origin === 'extension_auto') outcome.notificationId = await notify(tabId, outcome);
  await writeState(tabId, { ...(await readState(tabId)), outcome });
  await changed(tabId);
  return true;
}

/** Asks "Did you just apply?" for the listing, unless it is applied already or was marked or asked about within a day. */
async function suggest(tabId: number, listing: KnownListing | null, page: SentPage, sentAt: number): Promise<boolean> {
  const backend = await requireBackend();
  const target = await targetOf(backend, listing, page);
  if (target === null || (await handledBefore(target.keys, ['', 'asked:']))) return false;
  if (target.status !== null && target.status !== 'saved') return false;
  await remember(target.keys, 'asked:');
  const tab = await readState(tabId);
  await clearNotification(tab.outcome?.notificationId ?? null);
  const outcome: SuggestedOutcome = {
    kind: 'suggested',
    listing,
    page,
    title: target.title,
    company: target.company,
    sentAt,
    notificationId: null,
    at: Date.now(),
  };
  outcome.notificationId = await notify(tabId, outcome);
  await writeState(tabId, { ...(await readState(tabId)), outcome });
  await changed(tabId);
  return true;
}

async function carryOut(tabId: number, decision: Decision): Promise<boolean> {
  if (decision.action === 'none') return false;
  if (decision.action === 'mark') return mark(tabId, decision.listing, decision.page, decision.sentAt, 'extension_auto', false);
  return suggest(tabId, decision.listing, decision.page, decision.sentAt);
}

/** One signal: the decision, then what it says (nothing without a token: the tracker cannot be reached). */
async function handle(tabId: number, signal: Signal): Promise<boolean> {
  return serial(async () => {
    const config = await readConfig();
    const tab = await readState(tabId);
    const { tab: next, decision } = decide(tab, signal, config.autoApplied);
    await writeState(tabId, next);
    if (config.token === undefined) return false;
    try {
      return await carryOut(tabId, decision);
    } catch {
      // The backend could not be reached: the owner still has the panel's buttons.
      return false;
    }
  });
}

// ---- what the page scripts report -------------------------------------------------------------

/** The autofill script: the owner sent the form it filled (or pressed its send button). Only from a frame of the tab's fill. */
export async function frameSignal(
  tabId: number,
  documentId: string | undefined,
  { runId, kind }: { runId: string; kind: 'submit' | 'click' },
): Promise<{ accepted: boolean }> {
  const session = await readAutofill(tabId);
  if (session?.view.runId !== runId || session.view.undone || !session.frames.some((f) => f.documentId === documentId)) return { accepted: false };
  const page: SentPage = { url: session.pageUrl, title: session.pageTitle ?? '' };
  const listing: KnownListing | null = session.view.listing !== null ? { kind: 'saved', listing: session.view.listing } : await knownListingFor(tabId, session.pageUrl);
  const at = Date.now();
  await handle(tabId, kind === 'submit' ? { kind: 'strong', at, listing, page } : { kind: 'click', at, listing, page });
  return { accepted: true };
}

/** The content script: a form like an application form was sent on this page. */
export async function contentSubmit(tabId: number, pageUrl: string, referrer: string): Promise<{ accepted: boolean }> {
  let listing = await knownListingFor(tabId, pageUrl);
  if (listing === null && referrer !== '') {
    // The listing of the page the owner came from, when it is saved (as the autofill looks it up).
    try {
      const found = await lookupByUrl(await requireBackend(), referrer);
      if (found !== null) listing = { kind: 'saved', listing: found };
    } catch {
      // Not paired or not reachable: nothing to file it under.
    }
  }
  await handle(tabId, { kind: 'medium', at: Date.now(), listing, page: { url: pageUrl, title: '' } });
  return { accepted: listing !== null };
}

/** The content script (or the worker's question on a page load): this page confirms an application. */
export async function contentConfirmed(tabId: number, pageUrl: string): Promise<{ accepted: boolean }> {
  const listing = await knownListingFor(tabId, pageUrl);
  const accepted = await handle(tabId, { kind: 'confirmed', at: Date.now(), listing, page: { url: pageUrl, title: '' } });
  return { accepted };
}

async function askWatch(tabId: number): Promise<ContentRequests['content/sentWatch']['response'] | null> {
  for (let attempt = 0; attempt < WATCH_TRIES; attempt++) {
    try {
      return await callContent(tabId, 'content/sentWatch', { confirm: true });
    } catch {
      // The content script may not be there yet (document_idle).
      await new Promise((resolve) => setTimeout(resolve, WATCH_RETRY_MS));
    }
  }
  return null;
}

/**
 * A page finished loading. After a press of a send button the page moving on means sent; in a tab
 * that may hold an application (a send waiting, a listing it showed or the panel remembered), the
 * content script listens for a send and says whether the page confirms one.
 */
export async function sentTabLoaded(tabId: number): Promise<void> {
  const now = Date.now();
  const tab = await readState(tabId);
  if (tab.pending?.kind === 'click' && now - tab.pending.at <= CLICK_WINDOW_MS) await handle(tabId, { kind: 'navigated', at: now });
  const remembered = await readRemembered(tabId);
  const watching =
    (tab.pending !== null && now - tab.pending.at <= CONFIRM_WINDOW_MS) ||
    (tab.trail !== null && now - tab.trail.at < CONTEXT_MS) ||
    (remembered !== undefined && now - remembered.at < CONTEXT_MS);
  if (!watching) return;
  const answer = await askWatch(tabId);
  if (answer?.confirmed === true) await contentConfirmed(tabId, answer.url);
}

// ---- the panel ---------------------------------------------------------------------------------

function trackerUrl(backendUrl: string, listingId: string): string {
  return `${backendUrl}/jobs?listing=${encodeURIComponent(listingId)}`;
}

function toView(tab: SentTab, backendUrl: string): SentOutcomeView | null {
  const { outcome } = tab;
  if (outcome === null || !outcomeShown(outcome, Date.now())) return null;
  if (outcome.kind === 'suggested') return { kind: 'suggested', title: outcome.title, company: outcome.company, sentAt: new Date(outcome.sentAt).toISOString() };
  return {
    kind: 'marked',
    listingId: outcome.listingId,
    title: outcome.title,
    company: outcome.company,
    appliedAt: outcome.appliedAt,
    auto: outcome.auto,
    minimal: outcome.minimal,
    undone: outcome.undone,
    trackerUrl: trackerUrl(backendUrl, outcome.listingId),
  };
}

export async function sentView(tabId: number): Promise<SentView> {
  const config = await readConfig();
  return { tabId, paired: config.token !== undefined, autoApplied: config.autoApplied, outcome: toView(await readState(tabId), config.backendUrl) };
}

/** Undo: the listing goes back to the status it had (the owner's click in the extension). */
export async function undoSent(tabId: number): Promise<SentView> {
  await serial(async () => {
    const tab = await readState(tabId);
    const outcome = tab.outcome;
    if (outcome?.kind !== 'marked' || outcome.undone) throw new ExtensionError('no_listing');
    const backend = await requireBackend();
    try {
      await changeStatus(backend, outcome.listingId, { status: outcome.previous, origin: 'extension_manual' });
    } catch (error) {
      // The listing is gone from the tracker: nothing left to undo.
      if (!isStatus(error, 'LISTING_NOT_FOUND')) throw error;
    }
    await clearNotification(outcome.notificationId);
    await writeState(tabId, { ...tab, outcome: { ...outcome, undone: true, notificationId: null } });
    await changed(tabId);
  });
  return sentView(tabId);
}

/** "Mark as applied" on the question: the owner's click, at the time the application was sent. */
export async function acceptSent(tabId: number): Promise<SentView> {
  await serial(async () => {
    const tab = await readState(tabId);
    const outcome = tab.outcome;
    if (outcome?.kind !== 'suggested') throw new ExtensionError('no_listing');
    const marked = await mark(tabId, outcome.listing, outcome.page, outcome.sentAt, 'extension_manual', true);
    if (!marked) {
      // Applied already (or further on): the question is answered.
      await clearNotification(outcome.notificationId);
      await writeState(tabId, { ...(await readState(tabId)), outcome: null });
      await changed(tabId);
    }
  });
  return sentView(tabId);
}

/** Hides the panel's note; a question is not asked again for that listing within a day. */
export async function dismissSent(tabId: number): Promise<SentView> {
  await serial(async () => {
    const tab = await readState(tabId);
    await clearNotification(tab.outcome?.notificationId ?? null);
    await writeState(tabId, { ...tab, outcome: null });
    await changed(tabId);
  });
  return sentView(tabId);
}

function tabOfNotification(notificationId: string): number | null {
  const match = /^sent:(\d{1,10}):\d+$/.exec(notificationId);
  return match?.[1] === undefined ? null : Number(match[1]);
}

/** A notification's button: Undo / Open tracker on a mark, Mark as applied / Not now on a question. */
export async function onSentNotificationButton(notificationId: string, buttonIndex: number): Promise<void> {
  const tabId = tabOfNotification(notificationId);
  if (tabId === null) return;
  const { outcome } = await readState(tabId);
  await clearNotification(notificationId);
  if (outcome?.notificationId !== notificationId) return;
  if (outcome.kind === 'marked') {
    if (buttonIndex === 0) await undoSent(tabId);
    else await openTracker(outcome.listingId);
  } else if (buttonIndex === 0) {
    await acceptSent(tabId);
  } else {
    await dismissSent(tabId);
  }
}

/** A click on a mark's notification opens the listing in the tracker. */
export async function onSentNotificationClicked(notificationId: string): Promise<void> {
  const tabId = tabOfNotification(notificationId);
  if (tabId === null) return;
  const { outcome } = await readState(tabId);
  await clearNotification(notificationId);
  if (outcome?.kind === 'marked' && outcome.notificationId === notificationId) await openTracker(outcome.listingId);
}

async function openTracker(listingId: string): Promise<void> {
  const config = await readConfig();
  await chrome.tabs.create({ url: trackerUrl(config.backendUrl, listingId) });
}

export function isSentNotification(notificationId: string): boolean {
  return notificationId.startsWith(NOTIFICATION_PREFIX);
}

/** For tests: a fresh queue (a new worker "instance"). */
export function resetSentForTests(): void {
  queue = Promise.resolve();
}
