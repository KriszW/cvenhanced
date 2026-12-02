import type { APIRequestContext, BrowserContext, Worker } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { BACKEND, expect, expectAccessible, newTabId, openPanel, tabIds, test } from './fixtures';

// Importing the owner's LinkedIn profile (D-06, D-30) against a real backend (README.md, "Browser
// tests"). The profile pages are synthetic (test/fixtures/profile, a fictional person) and served
// under the site's own address by a page route, so the extension sees them where it would see
// the real ones; nothing reaches the site (the browser maps its name to this machine as well).
// The import needs no AI: it runs the same on a stack with or without an AI provider.
test.skip(process.env.E2E_SKIP_BACKEND !== undefined, 'E2E_SKIP_BACKEND is set');

const PROFILE = 'https://www.linkedin.com/in/alex-example/';
const FIXTURES = resolve(import.meta.dirname, '..', 'test', 'fixtures', 'profile', 'en');
const PAGES: Record<string, string> = {
  '/in/alex-example/': 'main.html',
  '/in/alex-example/details/experience/': 'details-experience.html',
};

/** Serves the synthetic profile pages under the site's address; anything else there is a 404. */
async function serveProfile(context: BrowserContext): Promise<void> {
  await context.route(/^https:\/\/([a-z]+\.)?linkedin\.com\//, async (route) => {
    const file = PAGES[new URL(route.request().url()).pathname];
    if (file === undefined || route.request().resourceType() !== 'document') {
      await route.fulfill({ status: 404, contentType: 'text/plain', body: 'not part of the test' });
      return;
    }
    await route.fulfill({ status: 200, contentType: 'text/html; charset=utf-8', body: await readFile(resolve(FIXTURES, file), 'utf8') });
  });
}

/** Creates a token as the owner (local-owner mode), as the web app's Settings page does, and stores it in the extension. */
async function pair(worker: Worker, request: APIRequestContext): Promise<string> {
  const created = await request.post(`${BACKEND}/api/v1/tokens`, { data: { name: 'Browser test (profile import)' } });
  expect(created.status()).toBe(201);
  const { id, token } = (await created.json()) as { id: string; token: string };
  await worker.evaluate(async ([backendUrl, secret]) => chrome.storage.local.set({ backendUrl, token: secret }), [BACKEND, token] as const);
  return id;
}

interface MainCv {
  revision: number;
  is_sample: boolean;
  document: { basics: { name: string }; work: { company: string; position: string; start_date: string; end_date?: string }[] };
}

async function mainCv(request: APIRequestContext): Promise<MainCv> {
  const response = await request.get(`${BACKEND}/api/v1/cv`);
  expect(response.status()).toBe(200);
  return (await response.json()) as MainCv;
}

/**
 * The sample CV as the main CV (saved as it is while nothing is saved), as the other tests use it.
 * A main CV that is not the sample is never changed: the apply step is then left out.
 */
async function ensureSampleCv(request: APIRequestContext): Promise<boolean> {
  const cv = await mainCv(request);
  if (!cv.is_sample) return cv.document.basics.name === 'Jordan Sample';
  const saved = await request.put(`${BACKEND}/api/v1/cv`, { data: { revision: cv.revision, document: cv.document } });
  expect(saved.status(), 'save the sample as the main CV').toBe(200);
  return true;
}

test('import the owner\'s profile: read the profile page and its "Show all" page, send it, apply it', async ({ context, worker, extensionId, request }) => {
  const tokenId = await pair(worker, request);
  await serveProfile(context);

  const before = await tabIds(worker);
  const page = await context.newPage();
  await page.goto(PROFILE);
  await expect(page.getByRole('heading', { level: 1, name: 'Alex Example' })).toBeVisible();
  const tabId = await newTabId(worker, before);

  // The panel shows the profile section instead of a listing, and has read nothing.
  const panel = await openPanel(context, extensionId, tabId);
  await expect(panel.getByRole('heading', { name: 'Profile' })).toBeVisible();
  await expect(panel.getByText('Import your own profile')).toBeVisible();
  await expect(panel.getByTestId('profile-page')).toHaveText('This page: your profile');
  await expect(panel.getByText('Nothing read yet.')).toBeVisible();
  await expect(panel.getByRole('heading', { name: 'Listing' })).toHaveCount(0);
  await expect(panel.getByRole('button', { name: 'Send to CVEnhanced' })).toBeDisabled();
  await expectAccessible(panel, 'profile section before reading');

  // The profile page: the first positions only.
  await panel.getByRole('button', { name: 'Read this page' }).click();
  await expect(panel.getByText('Read so far: Alex Example')).toBeVisible();
  await expect(panel.getByText('Experience: 3 positions from the profile page')).toBeVisible();
  await expect(panel.getByText('Skills: 2 skills from the profile page')).toBeVisible();
  await expect(panel.getByText(/open “Show all” and read that page too/).first()).toBeVisible();

  // The owner opens "Show all" in the tab; the panel follows and reads that page on the click.
  await page.bringToFront();
  await page.getByRole('link', { name: 'Show all 6 experiences' }).click();
  await expect(page).toHaveURL(`${PROFILE}details/experience/`);
  await panel.bringToFront();
  await expect(panel.getByTestId('profile-page')).toHaveText('This page: all of “Experience”');
  await panel.getByRole('button', { name: 'Read this page' }).click();
  await expect(panel.getByText('Experience: 6 positions from the details page')).toBeVisible();
  await expect(panel.getByText('Education: 1 school from the profile page')).toBeVisible();
  await expectAccessible(panel, 'profile section after reading two pages');

  // Send: an import in the backend, linked for review in the web app.
  await panel.getByRole('button', { name: 'Send to CVEnhanced' }).click();
  const review = panel.getByRole('link', { name: 'Review in the web app' });
  await expect(review).toBeVisible();
  const href = (await review.getAttribute('href')) ?? '';
  const importId = new URL(href).searchParams.get('import') ?? '';
  expect(href).toBe(`${BACKEND}/cv-import?import=${importId}`);
  await expectAccessible(panel, 'profile section after sending');

  const imported = await request.get(`${BACKEND}/api/v1/cv/imports/${importId}`);
  expect(imported.status()).toBe(200);
  const imp = (await imported.json()) as {
    status: string;
    format: string;
    file_name: string;
    draft: { basics: { name: string; profiles: { url: string }[] }; work: { company: string; position: string }[]; skills: { keywords: string[] }[]; languages: { fluency: string }[] };
    flags: { code: string }[];
  };
  expect(imp.status).toBe('ready');
  expect(imp.format).toBe('linkedin_profile');
  expect(imp.file_name).toBe('www.linkedin.com/in/alex-example');
  expect(imp.draft.basics.name).toBe('Alex Example');
  expect(imp.draft.basics.profiles.map((p) => p.url)).toEqual([PROFILE]);
  expect(imp.draft.work.map((w) => `${w.position} — ${w.company}`)).toEqual([
    'Senior Backend Engineer — Northwind Analytics',
    'Backend Engineer — Northwind Analytics',
    'Software Developer — Example Payments Kft.',
    'Working Student — Beispiel Daten GmbH',
    'Teaching Assistant — Example Coding School',
    'IT Intern — Riverside Library',
  ]);
  expect(imp.draft.skills[0]?.keywords).toEqual(['Go', 'PostgreSQL']);
  expect(imp.draft.languages.map((l) => l.fluency)).toEqual(['native', 'C1']);
  expect(imp.flags.map((f) => f.code)).toContain('level_mapped');

  // The review link opens the import in the web app, named as a profile import, where the backend
  // serves the web app (a stack). The bare backend of CI serves only the API: there the link's
  // address and the import list are checked instead.
  const [reviewPage] = await Promise.all([context.waitForEvent('page'), review.click()]);
  const webApp = await request.get(`${BACKEND}/cv-import`);
  if (webApp.ok() && (webApp.headers()['content-type'] ?? '').startsWith('text/html')) {
    await expect(reviewPage.getByRole('heading', { level: 1, name: 'Review the import' })).toBeVisible();
    await expect(reviewPage.getByTestId('import-source')).toHaveText('From LinkedIn profile');
  } else {
    await expect(reviewPage).toHaveURL(href);
    const listed = await request.get(`${BACKEND}/api/v1/cv/imports`, { params: { limit: 1 } });
    expect(listed.status()).toBe(200);
    const { items } = (await listed.json()) as { items: { id: string; format: string; file_name: string; status: string; flags: number }[] };
    expect(items[0]).toMatchObject({ id: importId, format: 'linkedin_profile', file_name: 'www.linkedin.com/in/alex-example', status: 'ready', flags: imp.flags.length });
  }
  await reviewPage.close();

  // Apply through the API: the main CV gets the positions; then the sample comes back for the other tests.
  if (await ensureSampleCv(request)) {
    const cv = await mainCv(request);
    const applied = await request.post(`${BACKEND}/api/v1/cv/imports/${importId}/apply`, { data: { mode: 'merge', revision: cv.revision } });
    expect(applied.status()).toBe(200);
    try {
      const merged = await mainCv(request);
      expect(merged.document.basics.name).toBe(cv.document.basics.name);
      const companies = merged.document.work.map((w) => w.company);
      expect(companies.filter((c) => c === 'Northwind Analytics')).toHaveLength(2);
      expect(companies).toContain('Riverside Library');
      const current = merged.document.work.find((w) => w.company === 'Northwind Analytics' && w.position === 'Senior Backend Engineer');
      expect(current).toMatchObject({ start_date: '2023-02' });
      expect(current?.end_date ?? '').toBe('');
    } finally {
      const revisions = await request.get(`${BACKEND}/api/v1/cv/revisions?limit=1`);
      const [kept] = ((await revisions.json()) as { items: { id: string }[] }).items;
      const restored = await request.post(`${BACKEND}/api/v1/cv/revisions/${kept?.id ?? ''}/restore`);
      expect(restored.status(), 'the CV before the import is restored').toBe(200);
    }
    expect((await mainCv(request)).document.work.map((w) => w.company)).toEqual(cv.document.work.map((w) => w.company));
  }

  // Clear forgets what was read.
  await panel.getByRole('button', { name: 'Clear' }).click();
  await expect(panel.getByText('Nothing read yet.')).toBeVisible();
  await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
});
