// The decisions about an application the owner sent (A-09), without side effects, so they can be
// tested on their own: which signal marks a listing as applied, which only asks "Did you just
// apply?", and how long a send waits for its confirmation. sent.ts carries them out.
//
// Signals (docs/design.md, "Adding sent applications to the tracker"):
// - strong: the owner sent a form the extension filled in this tab (a trusted submit), or pressed
//   its send button and the page moved on within CLICK_WINDOW_MS;
// - medium: on a page whose tab has a known listing, the owner sent a form that looks like an
//   application form;
// - confirmed: the page says the application is in ("Thank you for applying").
// Marked: strong; medium + confirmed within CONFIRM_WINDOW_MS; confirmed alone when the tab's known
// listing belongs to the page. Medium alone only asks. With "Add sent applications to the tracker
// automatically" off, every mark becomes a question.
import type { AutofillListing } from '../shared/autofill';
import type { ListingCapture } from '../shared/listing';
import type { ListingStatus } from '../shared/messages';

/** After a press of a form's send button, a page that moves on within this counts as sent. */
export const CLICK_WINDOW_MS = 15_000;
/** A send waits this long for its confirmation page. */
export const CONFIRM_WINDOW_MS = 30 * 60_000;
/** A listing the tab showed stays the tab's known listing this long (as the autofill's remembered one). */
export const CONTEXT_MS = 2 * 60 * 60_000;
/** A second signal for the same listing within this does nothing. */
export const REPEAT_MS = 24 * 60 * 60_000;

/** A listing the worker knows for a page: a capture (saved or not), or a saved listing by id. */
export type KnownListing = { kind: 'capture'; capture: ListingCapture } | { kind: 'saved'; listing: AutofillListing };

/** The page a signal came from: a listing saved from an application page alone is made of it. */
export interface SentPage {
  url: string;
  title: string;
}

/** The last listing page the tab showed (or the tab that opened it), for the pages that follow. */
export interface TrailListing {
  capture: ListingCapture;
  /** Its page's, canonical address's and apply link's origins: pages there belong to it. */
  origins: string[];
  at: number;
  /** Taken over from the tab that opened this one. */
  inherited: boolean;
}

/** A send that waits: for the page to move on (a click), or for its confirmation (medium). */
export interface Pending {
  kind: 'click' | 'medium';
  at: number;
  listing: KnownListing | null;
  page: SentPage;
}

export interface MarkedOutcome {
  kind: 'marked';
  listingId: string;
  title: string;
  company: string;
  /** When the application was sent (RFC 3339). */
  appliedAt: string;
  auto: boolean;
  minimal: boolean;
  undone: boolean;
  /** The status Undo puts back. */
  previous: ListingStatus;
  notificationId: string | null;
  at: number;
}

export interface SuggestedOutcome {
  kind: 'suggested';
  listing: KnownListing | null;
  page: SentPage;
  title: string;
  company: string;
  sentAt: number;
  notificationId: string | null;
  at: number;
}

export type Outcome = MarkedOutcome | SuggestedOutcome;

/** What the worker keeps per tab (chrome.storage.session). */
export interface SentTab {
  trail: TrailListing | null;
  pending: Pending | null;
  outcome: Outcome | null;
  updatedAt: number;
}

export function emptyTab(): SentTab {
  return { trail: null, pending: null, outcome: null, updatedAt: 0 };
}

export type Signal =
  | { kind: 'strong'; at: number; listing: KnownListing | null; page: SentPage }
  | { kind: 'click'; at: number; listing: KnownListing | null; page: SentPage }
  | { kind: 'navigated'; at: number }
  | { kind: 'medium'; at: number; listing: KnownListing | null; page: SentPage }
  | { kind: 'confirmed'; at: number; listing: KnownListing | null; page: SentPage };

/** Why a listing is marked or suggested (for tests and the design's table). */
export type Reason = 'sent' | 'sent_confirmed' | 'confirmed' | 'looks_sent';

export type Decision =
  | { action: 'none' }
  | { action: 'mark' | 'suggest'; listing: KnownListing | null; page: SentPage; sentAt: number; reason: Reason };

const NONE: Decision = { action: 'none' };

/** What a signal means for the tab: its new state and what to do. */
export function decide(tab: SentTab, signal: Signal, autoApplied: boolean): { tab: SentTab; decision: Decision } {
  const act = (listing: KnownListing | null, page: SentPage, sentAt: number, reason: Reason): Decision => ({
    action: autoApplied ? 'mark' : 'suggest',
    listing,
    page,
    sentAt,
    reason,
  });
  const pending = tab.pending;
  switch (signal.kind) {
    case 'strong':
      return { tab: { ...tab, pending: null }, decision: act(signal.listing, signal.page, signal.at, 'sent') };
    case 'click':
      return { tab: { ...tab, pending: { kind: 'click', at: signal.at, listing: signal.listing, page: signal.page } }, decision: NONE };
    case 'navigated':
      if (pending?.kind !== 'click') return { tab, decision: NONE };
      // A press of the send button and then another page: sent. Long after the press: forgotten.
      if (signal.at - pending.at <= CLICK_WINDOW_MS) return { tab: { ...tab, pending: null }, decision: act(pending.listing, pending.page, pending.at, 'sent') };
      return { tab: { ...tab, pending: null }, decision: NONE };
    case 'medium':
      // A form like an application form, on a page of no known listing: nothing to file it under.
      if (signal.listing === null) return { tab, decision: NONE };
      return {
        tab: { ...tab, pending: { kind: 'medium', at: signal.at, listing: signal.listing, page: signal.page } },
        decision: { action: 'suggest', listing: signal.listing, page: signal.page, sentAt: signal.at, reason: 'looks_sent' },
      };
    case 'confirmed': {
      if (pending !== null && signal.at - pending.at <= CONFIRM_WINDOW_MS) {
        const listing = pending.listing ?? signal.listing;
        // A press of the send button with nothing known about the listing still counts (the extension filled the form).
        if (listing !== null || pending.kind === 'click') return { tab: { ...tab, pending: null }, decision: act(listing, pending.page, pending.at, 'sent_confirmed') };
      }
      const rest = pending !== null && signal.at - pending.at > CONFIRM_WINDOW_MS ? { ...tab, pending: null } : tab;
      // A confirmation page alone: only for the listing the tab knows for this page.
      if (signal.listing === null) return { tab: rest, decision: NONE };
      return { tab: rest, decision: act(signal.listing, signal.page, signal.at, 'confirmed') };
    }
  }
}

/** Whether a key was handled within REPEAT_MS. */
export function handledRecently(recent: Record<string, number>, key: string, now: number): boolean {
  const at = recent[key];
  return at !== undefined && now - at < REPEAT_MS;
}

/** The recent map without entries older than REPEAT_MS. */
export function pruneRecent(recent: Record<string, number>, now: number): Record<string, number> {
  return Object.fromEntries(Object.entries(recent).filter(([, at]) => now - at < REPEAT_MS));
}

/** Whether the outcome still shows in the panel: a question for CONTEXT_MS, a mark until dismissed. */
export function outcomeShown(outcome: Outcome | null, now: number): boolean {
  if (outcome === null) return false;
  return outcome.kind === 'marked' || now - outcome.at < CONTEXT_MS;
}
