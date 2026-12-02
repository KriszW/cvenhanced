import type { MantineColor } from '@mantine/core';
import type { Schemas } from '@/shared/api/client';
import type { ListingStatus } from './queries';

/** Every status, in tracker order. */
export const listingStatuses = [
  'saved',
  'applied',
  'interviewing',
  'offer',
  'rejected',
  'withdrawn',
  'archived',
] as const satisfies readonly ListingStatus[];

/** The board's columns: every status but archived (archived listings are retired). */
export const boardStatuses = listingStatuses.filter((s) => s !== 'archived');

/** Status colours are theme colour names; the badge's text always names the status too. */
export const statusColor: Record<ListingStatus, MantineColor> = {
  saved: 'gray',
  applied: 'blue',
  interviewing: 'accent',
  offer: 'brand',
  rejected: 'red',
  withdrawn: 'gray',
  archived: 'gray',
};

export function isListingStatus(value: string | null | undefined): value is ListingStatus {
  return listingStatuses.some((s) => s === value);
}

/** The list's tabs: active (all but archived), each status, or all. */
export const listTabs = ['active', ...listingStatuses, 'all'] as const;
export type ListTab = (typeof listTabs)[number];

export function tabStatuses(tab: ListTab): readonly ListingStatus[] {
  if (tab === 'all') return [];
  if (tab === 'active') return boardStatuses;
  return [tab];
}

/**
 * The note on a status change the browser extension made (A-09): by itself when it saw an
 * application sent, or on the owner's click there. null for the web app (and an origin this build
 * does not know, or one an older backend left out).
 */
export function originNote(origin: Schemas['ListingStatusOrigin'] | undefined): 'history.byExtensionAuto' | 'history.byExtension' | null {
  if (origin === 'extension_auto') return 'history.byExtensionAuto';
  if (origin === 'extension_manual') return 'history.byExtension';
  return null;
}

/** Whether the extension added the listing's application by itself and the listing has no text yet (a page it knew too little of). */
export function needsCompleting(listing: Schemas['Listing']): boolean {
  return listing.description_text.trim() === '' && listing.status_history.some((c) => c.origin === 'extension_auto');
}
