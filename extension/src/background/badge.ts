// The toolbar badge: per tab, set while the tab holds a detected listing, cleared otherwise.
import { BADGE_THRESHOLD, type ListingCapture } from '../shared/listing';
import { palette } from '../theme';

export function deservesBadge(capture: ListingCapture | null | undefined): boolean {
  if (!capture) return false;
  return capture.detection !== 'heuristic' || capture.confidence >= BADGE_THRESHOLD;
}

export async function setBadge(tabId: number, on: boolean): Promise<void> {
  try {
    if (!on) {
      await chrome.action.setBadgeText({ tabId, text: '' });
      return;
    }
    await chrome.action.setBadgeBackgroundColor({ tabId, color: palette.badgeBackground });
    if (typeof chrome.action.setBadgeTextColor === 'function') {
      await chrome.action.setBadgeTextColor({ tabId, color: palette.badgeText });
    }
    await chrome.action.setBadgeText({ tabId, text: chrome.i18n.getMessage('badgeJob') });
  } catch {
    // The tab is gone.
  }
}
