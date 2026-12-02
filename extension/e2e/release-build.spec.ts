// The release build (dist/, exactly what "Load unpacked" uses) loads, starts its service worker,
// asks for no host access, and its content script reports a listing. The other specs use the
// browser-test build, which only adds host permissions (README.md, "Browser tests").
import { existsSync } from 'node:fs';
import { expect, FIXTURES, RELEASE_BUILD, test } from './fixtures';

test.use({ extensionDir: RELEASE_BUILD });
test.skip(!existsSync(`${RELEASE_BUILD}/manifest.json`), 'run `npm run build` first');

test('the release build loads and detects a listing', async ({ context, worker }) => {
  const manifest = await worker.evaluate(() => chrome.runtime.getManifest());
  expect(manifest.manifest_version).toBe(3);
  expect(manifest.host_permissions ?? []).toEqual([]);

  const url = `${FIXTURES}/careers/jsonld-only.html`;
  const page = await context.newPage();
  await page.goto(url);
  // Without host access the worker cannot read tab URLs: find the tab through what it stored.
  await expect
    .poll(async () =>
      worker.evaluate(async (wanted) => {
        const all = await chrome.storage.session.get(null);
        const entry = Object.entries(all).find(([key, value]) => key.startsWith('tab:') && (value as { capture: { url: string } }).capture.url === wanted);
        if (!entry) return null;
        return chrome.action.getBadgeText({ tabId: Number(entry[0].slice(4)) });
      }, url),
    )
    .toBe('JOB');
});
