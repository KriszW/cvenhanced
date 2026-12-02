// A Playwright test with the extension loaded: a persistent Chromium profile, the extension's id
// and its service worker (for reading badges, which live in browser UI).
import AxeBuilder from '@axe-core/playwright';
import { test as base, chromium, type BrowserContext, type Page, type Worker } from '@playwright/test';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { join, resolve } from 'node:path';

export const FIXTURES = `http://localhost:${process.env.E2E_FIXTURE_PORT ?? '8484'}`;
/** The same pages on a second origin (a form inside another site's frame); the e2e build may read it. */
export const FRAME_FIXTURES = `http://localhost:${process.env.E2E_FRAME_PORT ?? '8486'}`;
/** The same second port under another host name: an origin the e2e build may not read. */
export const BLOCKED_FRAME_FIXTURES = `http://127.0.0.1:${process.env.E2E_FRAME_PORT ?? '8486'}`;
export const BACKEND = (process.env.E2E_BACKEND_URL ?? 'http://localhost:8494').replace(/\/+$/, '');
export const E2E_BUILD = resolve(import.meta.dirname, '..', 'dist-e2e');
export const RELEASE_BUILD = resolve(import.meta.dirname, '..', 'dist');
const PROFILES = resolve(import.meta.dirname, '..', '.e2e-profile');

interface ExtensionFixtures {
  extensionDir: string;
  context: BrowserContext;
  /** Where Chrome saves downloads: inside the throwaway profile, deleted with it. */
  downloadsDir: string;
  extensionId: string;
  worker: Worker;
}

const downloadDirs = new WeakMap<BrowserContext, string>();

export const test = base.extend<ExtensionFixtures>({
  extensionDir: [E2E_BUILD, { option: true }],
  context: async ({ extensionDir }, use) => {
    await mkdir(PROFILES, { recursive: true });
    const profile = await mkdtemp(join(PROFILES, 'run-'));
    // Downloads stay inside the profile, never in the machine's own Downloads folder.
    const downloads = join(profile, 'downloads');
    await mkdir(join(profile, 'Default'), { recursive: true });
    await writeFile(
      join(profile, 'Default', 'Preferences'),
      JSON.stringify({ download: { default_directory: downloads, prompt_for_download: false, directory_upgrade: true } }),
    );
    const context = await chromium.launchPersistentContext(profile, {
      channel: 'chromium',
      headless: process.env.HEADED === undefined,
      args: [
        `--disable-extensions-except=${extensionDir}`,
        `--load-extension=${extensionDir}`,
        // The profile import's tests serve synthetic pages under the site's address (page routes);
        // should anything get past them, it reaches this machine, never the site.
        '--host-resolver-rules=MAP linkedin.com 127.0.0.1, MAP *.linkedin.com 127.0.0.1',
      ],
    });
    downloadDirs.set(context, downloads);
    await use(context);
    await context.close();
    await rm(profile, { recursive: true, force: true });
  },
  downloadsDir: async ({ context }, use) => {
    await use(downloadDirs.get(context) ?? '');
  },
  worker: async ({ context }, use) => {
    const worker = context.serviceWorkers().find((w) => w.url().endsWith('/service-worker.js')) ?? (await context.waitForEvent('serviceworker'));
    await use(worker);
  },
  extensionId: async ({ worker }, use) => {
    await use(new URL(worker.url()).host);
  },
});

/**
 * Hands downloads back to Chrome's own download manager. Playwright's handling saves every file
 * under a random name, which would hide the name the extension gave (chrome.downloads `filename`).
 */
export async function useChromeDownloads(context: BrowserContext): Promise<void> {
  const page = context.pages()[0] ?? (await context.newPage());
  const cdp = await context.newCDPSession(page);
  await cdp.send('Browser.setDownloadBehavior', { behavior: 'default' });
  await cdp.detach();
}

export const expect = test.expect;

/** The tab id of an open page, looked up by its URL in the service worker. */
export async function tabIdOf(worker: Worker, url: string): Promise<number> {
  for (let attempt = 0; attempt < 50; attempt++) {
    const id = await worker.evaluate(async (wanted) => {
      const tabs = await chrome.tabs.query({});
      return tabs.find((t) => t.url === wanted)?.id ?? null;
    }, url);
    if (id !== null) return id;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`no tab with ${url}`);
}

export async function badgeText(worker: Worker, tabId: number): Promise<string> {
  return worker.evaluate((id) => chrome.action.getBadgeText({ tabId: id }), tabId);
}

/** The side panel's page for one tab, opened as a page (Playwright cannot open the real side panel). */
export async function openPanel(context: BrowserContext, extensionId: string, tabId: number): Promise<Page> {
  const panel = await context.newPage();
  await panel.goto(`chrome-extension://${extensionId}/sidepanel.html?tabId=${String(tabId)}`);
  return panel;
}

const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'];

/**
 * Axe on an extension page (the side panel, the options page) in the dark and the light scheme:
 * the extension follows the browser's scheme by default, so the page changes with the emulated one.
 */
export async function expectAccessible(page: Page, what = ''): Promise<void> {
  for (const scheme of ['dark', 'light'] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    await expect(page.locator('html'), `${what}: the page follows the ${scheme} scheme`).toHaveAttribute('data-mantine-color-scheme', scheme);
    const results = await new AxeBuilder({ page }).withTags(WCAG).analyze();
    const found = results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => `${n.target.join(' ')} (${n.failureSummary ?? ''})`).join('; ')}`);
    expect(found, `${what} (${scheme})`).toEqual([]);
  }
}

/** The id of a tab opened after `before` was taken (for pages whose address the worker may not read). */
export async function newTabId(worker: Worker, before: readonly number[]): Promise<number> {
  for (let attempt = 0; attempt < 50; attempt++) {
    const ids = await worker.evaluate(async () => (await chrome.tabs.query({})).map((t) => t.id ?? -1));
    const fresh = ids.filter((id) => id >= 0 && !before.includes(id));
    if (fresh.length === 1 && fresh[0] !== undefined) return fresh[0];
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error('no new tab');
}

/** The ids of the open tabs. */
export async function tabIds(worker: Worker): Promise<number[]> {
  return worker.evaluate(async () => (await chrome.tabs.query({})).map((t) => t.id ?? -1));
}
