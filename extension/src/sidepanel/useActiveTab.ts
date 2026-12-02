// The tab the panel shows: the active tab of the panel's window, following tab switches. A
// `?tabId=` parameter pins one tab (used by the browser tests, which open the panel as a page).
import { useEffect, useState } from 'react';

export function tabIdFromSearch(search: string): number | null {
  const value = new URLSearchParams(search).get('tabId');
  if (value === null || !/^\d{1,10}$/.test(value)) return null;
  return Number(value);
}

export interface ActiveTab {
  tabId: number | null;
  ready: boolean;
}

export function useActiveTab(): ActiveTab {
  const [state, setState] = useState<ActiveTab>(() => {
    const pinned = tabIdFromSearch(location.search);
    return pinned === null ? { tabId: null, ready: false } : { tabId: pinned, ready: true };
  });

  useEffect(() => {
    if (tabIdFromSearch(location.search) !== null) return undefined;
    let windowId: number | undefined;
    let cancelled = false;

    const refresh = async (): Promise<void> => {
      try {
        const current = await chrome.windows.getCurrent();
        windowId = current.id;
        const [tab] = await chrome.tabs.query({ active: true, windowId });
        if (!cancelled) setState({ tabId: tab?.id ?? null, ready: true });
      } catch {
        if (!cancelled) setState({ tabId: null, ready: true });
      }
    };
    const onActivated = (info: chrome.tabs.OnActivatedInfo): void => {
      if (windowId === undefined || info.windowId === windowId) setState({ tabId: info.tabId, ready: true });
    };

    void refresh();
    chrome.tabs.onActivated.addListener(onActivated);
    return () => {
      cancelled = true;
      chrome.tabs.onActivated.removeListener(onActivated);
    };
  }, []);

  return state;
}
