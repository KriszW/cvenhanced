// Asking a tab's content script (the detector, declared on every page).
import { callContent, ExtensionError, type ContentRequests, type ContentRequestType } from '../shared/messages';

/**
 * Asks the tab's content script. A tab without one (a page loaded before the extension, or a
 * reload of it) gets it injected once, which works with the host permission of the declared
 * content script or with activeTab after the user clicked the toolbar button.
 */
export async function askContent<K extends ContentRequestType>(
  tabId: number,
  type: K,
  payload: ContentRequests[K]['request'],
): Promise<ContentRequests[K]['response']> {
  try {
    return await callContent(tabId, type, payload);
  } catch {
    // Injected below.
  }
  try {
    await chrome.scripting.executeScript({ target: { tabId, frameIds: [0] }, files: ['content.js'] });
    return await callContent(tabId, type, payload);
  } catch {
    throw new ExtensionError('tab_unavailable');
  }
}
