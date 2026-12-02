import { describe, expect, it } from 'vitest';
import type { ListingCapture } from '../shared/listing';
import {
  CLICK_WINDOW_MS,
  CONFIRM_WINDOW_MS,
  CONTEXT_MS,
  decide,
  emptyTab,
  handledRecently,
  outcomeShown,
  pruneRecent,
  REPEAT_MS,
  type KnownListing,
  type SentPage,
} from './sentMachine';

const T0 = 1_700_000_000_000;
const PAGE: SentPage = { url: 'https://jobs.example/apply/1', title: 'Apply — Senior Go Engineer' };
const CONFIRM_PAGE: SentPage = { url: 'https://jobs.example/apply/1/thanks', title: 'Thank you for applying' };

const CAPTURE: ListingCapture = {
  url: 'https://jobs.example/jobs/1',
  source: 'generic',
  detection: 'json_ld',
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  description_text: 'Go and PostgreSQL.',
  requirements: [],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [],
  confidence: 0.9,
  captured_at: '2026-11-28T10:00:00.000Z',
};

const KNOWN: KnownListing = { kind: 'capture', capture: CAPTURE };

describe('decide', () => {
  it('marks on a strong signal when autoApplied is on, and only suggests when it is off', () => {
    const auto = decide(emptyTab(), { kind: 'strong', at: T0, listing: KNOWN, page: PAGE }, true);
    expect(auto.decision).toEqual({ action: 'mark', listing: KNOWN, page: PAGE, sentAt: T0, reason: 'sent' });
    expect(auto.tab.pending).toBeNull();

    const off = decide(emptyTab(), { kind: 'strong', at: T0, listing: KNOWN, page: PAGE }, false);
    expect(off.decision).toEqual({ action: 'suggest', listing: KNOWN, page: PAGE, sentAt: T0, reason: 'sent' });
  });

  it('marks on a strong signal even without a known listing (minimal capture fallback)', () => {
    const { decision } = decide(emptyTab(), { kind: 'strong', at: T0, listing: null, page: PAGE }, true);
    expect(decision).toEqual({ action: 'mark', listing: null, page: PAGE, sentAt: T0, reason: 'sent' });
  });

  it('waits after a send-button click, then marks when the page moves on within CLICK_WINDOW_MS', () => {
    const clicked = decide(emptyTab(), { kind: 'click', at: T0, listing: KNOWN, page: PAGE }, true);
    expect(clicked.decision).toEqual({ action: 'none' });
    expect(clicked.tab.pending).toEqual({ kind: 'click', at: T0, listing: KNOWN, page: PAGE });

    const moved = decide(clicked.tab, { kind: 'navigated', at: T0 + CLICK_WINDOW_MS }, true);
    expect(moved.decision).toEqual({ action: 'mark', listing: KNOWN, page: PAGE, sentAt: T0, reason: 'sent' });
    expect(moved.tab.pending).toBeNull();
  });

  it('forgets a click once CLICK_WINDOW_MS has passed before navigation', () => {
    const clicked = decide(emptyTab(), { kind: 'click', at: T0, listing: KNOWN, page: PAGE }, true);
    const late = decide(clicked.tab, { kind: 'navigated', at: T0 + CLICK_WINDOW_MS + 1 }, true);
    expect(late.decision).toEqual({ action: 'none' });
    expect(late.tab.pending).toBeNull();
  });

  it('suggests on a medium signal with a known listing, and does nothing without one', () => {
    const unknown = decide(emptyTab(), { kind: 'medium', at: T0, listing: null, page: PAGE }, true);
    expect(unknown.decision).toEqual({ action: 'none' });
    expect(unknown.tab.pending).toBeNull();

    const medium = decide(emptyTab(), { kind: 'medium', at: T0, listing: KNOWN, page: PAGE }, true);
    expect(medium.decision).toEqual({ action: 'suggest', listing: KNOWN, page: PAGE, sentAt: T0, reason: 'looks_sent' });
    expect(medium.tab.pending).toEqual({ kind: 'medium', at: T0, listing: KNOWN, page: PAGE });
  });

  it('upgrades a pending medium submit to a mark when confirmed within CONFIRM_WINDOW_MS', () => {
    const medium = decide(emptyTab(), { kind: 'medium', at: T0, listing: KNOWN, page: PAGE }, true);
    const confirmed = decide(medium.tab, { kind: 'confirmed', at: T0 + CONFIRM_WINDOW_MS, listing: null, page: CONFIRM_PAGE }, true);
    expect(confirmed.decision).toEqual({ action: 'mark', listing: KNOWN, page: PAGE, sentAt: T0, reason: 'sent_confirmed' });
    expect(confirmed.tab.pending).toBeNull();

    // With autoApplied off, the upgraded decision stays a suggestion.
    const confirmedOff = decide(medium.tab, { kind: 'confirmed', at: T0 + 10_000, listing: null, page: CONFIRM_PAGE }, false);
    expect(confirmedOff.decision).toEqual({ action: 'suggest', listing: KNOWN, page: PAGE, sentAt: T0, reason: 'sent_confirmed' });
  });

  it('upgrades a pending click with no known listing when confirmed within CONFIRM_WINDOW_MS', () => {
    const clicked = decide(emptyTab(), { kind: 'click', at: T0, listing: null, page: PAGE }, true);
    const confirmed = decide(clicked.tab, { kind: 'confirmed', at: T0 + 5_000, listing: null, page: CONFIRM_PAGE }, true);
    expect(confirmed.decision).toEqual({ action: 'mark', listing: null, page: PAGE, sentAt: T0, reason: 'sent_confirmed' });
    expect(confirmed.tab.pending).toBeNull();
  });

  it('expires pending after CONFIRM_WINDOW_MS and falls back to standalone confirmation rules', () => {
    const medium = decide(emptyTab(), { kind: 'medium', at: T0, listing: KNOWN, page: PAGE }, true);
    const tooLateNoListing = decide(medium.tab, { kind: 'confirmed', at: T0 + CONFIRM_WINDOW_MS + 1, listing: null, page: CONFIRM_PAGE }, true);
    expect(tooLateNoListing.decision).toEqual({ action: 'none' });
    expect(tooLateNoListing.tab.pending).toBeNull();

    const tooLateWithListing = decide(medium.tab, { kind: 'confirmed', at: T0 + CONFIRM_WINDOW_MS + 1, listing: KNOWN, page: CONFIRM_PAGE }, true);
    expect(tooLateWithListing.decision).toEqual({ action: 'mark', listing: KNOWN, page: CONFIRM_PAGE, sentAt: T0 + CONFIRM_WINDOW_MS + 1, reason: 'confirmed' });
  });

  it('marks a standalone confirmation only when the tab knows a listing for the page', () => {
    expect(decide(emptyTab(), { kind: 'confirmed', at: T0, listing: null, page: CONFIRM_PAGE }, true).decision).toEqual({ action: 'none' });
    expect(decide(emptyTab(), { kind: 'confirmed', at: T0, listing: KNOWN, page: CONFIRM_PAGE }, true).decision).toEqual({
      action: 'mark',
      listing: KNOWN,
      page: CONFIRM_PAGE,
      sentAt: T0,
      reason: 'confirmed',
    });
  });
});

describe('idempotency and outcome window helpers', () => {
  it('treats keys within REPEAT_MS as recently handled and prunes older ones', () => {
    const recent = { a: T0, b: T0 - REPEAT_MS };
    expect(handledRecently(recent, 'a', T0 + REPEAT_MS - 1)).toBe(true);
    expect(handledRecently(recent, 'a', T0 + REPEAT_MS)).toBe(false);
    expect(pruneRecent(recent, T0 + 1)).toEqual({ a: T0 });
  });

  it('keeps marked outcomes visible until dismissed, and suggestions for CONTEXT_MS', () => {
    expect(outcomeShown(null, T0)).toBe(false);
    expect(
      outcomeShown(
        {
          kind: 'marked',
          listingId: '1',
          title: 'Engineer',
          company: 'Acme',
          appliedAt: '2026-11-28T10:00:00Z',
          auto: true,
          minimal: false,
          undone: false,
          previous: 'saved',
          notificationId: null,
          at: T0,
        },
        T0 + CONTEXT_MS * 10,
      ),
    ).toBe(true);
    const suggestion = { kind: 'suggested' as const, listing: KNOWN, page: PAGE, title: 'Engineer', company: 'Acme', sentAt: T0, notificationId: null, at: T0 };
    expect(outcomeShown(suggestion, T0 + CONTEXT_MS - 1)).toBe(true);
    expect(outcomeShown(suggestion, T0 + CONTEXT_MS)).toBe(false);
  });
});
