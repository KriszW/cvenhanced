// A small in-memory stand-in for the chrome.* APIs the extension uses, for unit tests.
import { vi } from 'vitest';

type Listener = (...args: unknown[]) => unknown;

export const EXTENSION_ID = 'abcdefghijklmnopabcdefghijklmnop';
export const EXTENSION_ORIGIN = `chrome-extension://${EXTENSION_ID}/`;

function event() {
  const listeners = new Set<Listener>();
  return {
    addListener: (l: Listener) => listeners.add(l),
    removeListener: (l: Listener) => listeners.delete(l),
    hasListener: (l: Listener) => listeners.has(l),
    listeners,
  };
}

function storageArea() {
  let data: Record<string, unknown> = {};
  return {
    get: vi.fn((keys?: string | string[] | null) => {
      if (keys === null || keys === undefined) return Promise.resolve(structuredClone(data));
      const list = Array.isArray(keys) ? keys : [keys];
      const out: Record<string, unknown> = {};
      for (const key of list) if (key in data) out[key] = structuredClone(data[key]);
      return Promise.resolve(out);
    }),
    set: vi.fn((items: Record<string, unknown>) => {
      data = { ...data, ...structuredClone(items) };
      return Promise.resolve();
    }),
    remove: vi.fn((keys: string | string[]) => {
      for (const key of Array.isArray(keys) ? keys : [keys]) Reflect.deleteProperty(data, key);
      return Promise.resolve();
    }),
    clear: vi.fn(() => {
      data = {};
      return Promise.resolve();
    }),
    setAccessLevel: vi.fn(() => Promise.resolve()),
    dump: () => data,
  };
}

export function createFakeChrome() {
  const badges = new Map<number, string>();
  const alarms = new Map<string, { name: string; periodInMinutes?: number }>();
  const downloads: { id: number; url: string; filename: string; state: 'in_progress' | 'complete' | 'interrupted' }[] = [];
  const onDownloadChanged = event();
  const fake = {
    runtime: {
      id: EXTENSION_ID,
      getURL: (path: string) => `${EXTENSION_ORIGIN}${path}`,
      sendMessage: vi.fn((_message: unknown): Promise<unknown> => Promise.resolve(undefined)),
      onMessage: event(),
      openOptionsPage: vi.fn(() => Promise.resolve()),
      getPlatformInfo: vi.fn(() => Promise.resolve({ os: 'linux', arch: 'x86-64', nacl_arch: 'x86-64' })),
    },
    storage: { local: storageArea(), session: storageArea() },
    tabs: {
      sendMessage: vi.fn((): Promise<unknown> => Promise.reject(new Error('Could not establish connection. Receiving end does not exist.'))),
      query: vi.fn(() => Promise.resolve([])),
      create: vi.fn((properties: { url: string }) => Promise.resolve({ id: 99, url: properties.url })),
      onActivated: event(),
      onUpdated: event(),
      onRemoved: event(),
      onCreated: event(),
    },
    windows: { getCurrent: vi.fn(() => Promise.resolve({ id: 1 })) },
    action: {
      setBadgeText: vi.fn(({ tabId, text }: { tabId: number; text: string }) => {
        badges.set(tabId, text);
        return Promise.resolve();
      }),
      setBadgeBackgroundColor: vi.fn(() => Promise.resolve()),
      setBadgeTextColor: vi.fn(() => Promise.resolve()),
      badges,
    },
    i18n: {
      getMessage: (key: string) => (key === 'badgeJob' ? 'JOB' : ''),
      getUILanguage: () => 'en-US',
    },
    permissions: {
      contains: vi.fn(() => Promise.resolve(true)),
      request: vi.fn(() => Promise.resolve(true)),
      remove: vi.fn(() => Promise.resolve(true)),
    },
    scripting: { executeScript: vi.fn((_injection: unknown): Promise<unknown> => Promise.reject(new Error('Cannot access contents of the page'))) },
    sidePanel: { setPanelBehavior: vi.fn(() => Promise.resolve()) },
    alarms: {
      create: vi.fn((name: string, info: { periodInMinutes?: number }) => {
        alarms.set(name, { name, ...info });
        return Promise.resolve();
      }),
      get: vi.fn((name: string) => Promise.resolve(alarms.get(name))),
      clear: vi.fn((name: string) => Promise.resolve(alarms.delete(name))),
      onAlarm: event(),
      all: alarms,
    },
    notifications: {
      create: vi.fn((id: string, _options: chrome.notifications.NotificationCreateOptions) => Promise.resolve(id)),
      clear: vi.fn(() => Promise.resolve(true)),
      onClicked: event(),
      onButtonClicked: event(),
    },
    downloads: {
      /** Completes at once unless a test says otherwise (`nextState`). */
      nextState: 'complete' as 'in_progress' | 'complete' | 'interrupted',
      download: vi.fn((options: { url: string; filename?: string }) => {
        const id = downloads.length + 1;
        const state = fake.downloads.nextState;
        downloads.push({ id, url: options.url, filename: options.filename ?? '', state });
        queueMicrotask(() => {
          if (state !== 'in_progress') for (const l of onDownloadChanged.listeners) l({ id, state: { previous: 'in_progress', current: state } });
        });
        return Promise.resolve(id);
      }),
      search: vi.fn((query: { id?: number }) => Promise.resolve(downloads.filter((d) => query.id === undefined || d.id === query.id))),
      onChanged: onDownloadChanged,
      items: downloads,
    },
  };
  return fake;
}

export type FakeChrome = ReturnType<typeof createFakeChrome>;

export function installFakeChrome(): FakeChrome {
  const fake = createFakeChrome();
  vi.stubGlobal('chrome', fake);
  return fake;
}

/** A sender as Chrome describes a content script in a tab's top frame. */
export function contentSender(url: string, tabId = 7, documentId = 'doc-1'): chrome.runtime.MessageSender {
  return { id: EXTENSION_ID, url, tab: { id: tabId } as chrome.tabs.Tab, frameId: 0, documentId, origin: new URL(url).origin };
}

/** A sender as Chrome describes an extension page (panel or options). */
export function pageSender(path = 'sidepanel.html'): chrome.runtime.MessageSender {
  return { id: EXTENSION_ID, url: `${EXTENSION_ORIGIN}${path}`, origin: EXTENSION_ORIGIN.slice(0, -1) };
}
