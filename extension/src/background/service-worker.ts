// The service worker: the only context that talks to the backend and holds the token (D-26).
import { inheritListing } from './autofill';
import { dispatch, onTabRemoved, verifyTab } from './handlers';
import { onNotificationClicked, pollNow, POLL_ALARM, resumePolling } from './jobs';
import { tabLoaded } from './profile';
import { inheritSent, isSentNotification, onSentNotificationButton, onSentNotificationClicked, sentTabLoaded } from './sent';

// Content scripts must not read extension storage at all (the token lives there).
void chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' }).catch(() => undefined);

// The toolbar button opens the side panel.
void chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true }).catch(() => undefined);

chrome.runtime.onMessage.addListener((raw: unknown, sender, sendResponse) => {
  void dispatch(raw, sender).then(sendResponse);
  return true;
});

// A finished load may be a new document in a tab that held a listing: drop it if so. A panel
// showing the tab's profile asks again (the owner may have opened a "Show all" page). A tab that
// may hold an application listens for it being sent, or for its confirmation page (A-09).
chrome.tabs.onUpdated.addListener((tabId, info) => {
  if (info.status !== 'complete') return;
  void verifyTab(tabId).catch(() => undefined);
  void tabLoaded(tabId).catch(() => undefined);
  void sentTabLoaded(tabId).catch(() => undefined);
});

chrome.tabs.onRemoved.addListener((tabId) => {
  void onTabRemoved(tabId).catch(() => undefined);
});

// An application page opened in a new tab from a listing ("Apply"): its fill, and the application
// sent there, are for that listing.
chrome.tabs.onCreated.addListener((tab) => {
  if (tab.id === undefined) return;
  void inheritListing(tab.id, tab.openerTabId).catch(() => undefined);
  void inheritSent(tab.id, tab.openerTabId).catch(() => undefined);
});

// Tailorings in progress: an alarm wakes a sleeping worker, which then polls again.
chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === POLL_ALARM) void pollNow().catch(() => undefined);
});

chrome.notifications.onClicked.addListener((notificationId) => {
  if (isSentNotification(notificationId)) void onSentNotificationClicked(notificationId).catch(() => undefined);
  else void onNotificationClicked(notificationId).catch(() => undefined);
});

// "Marked as applied": Undo / Open tracker; "Did you just apply?": Mark as applied / Not now.
chrome.notifications.onButtonClicked.addListener((notificationId, buttonIndex) => {
  if (isSentNotification(notificationId)) void onSentNotificationButton(notificationId, buttonIndex).catch(() => undefined);
});

// A restarted worker (or browser) carries on with what the previous one was following.
void resumePolling().catch(() => undefined);
