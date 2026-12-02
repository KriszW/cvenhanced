import type { APIRequestContext, BrowserContext, Page, Worker } from '@playwright/test';
import { BACKEND, badgeText, expect, expectAccessible, FIXTURES, openPanel, tabIdOf, test } from './fixtures';

// Automatic tracking of sent applications (A-09): when the owner sends a form they filled or
// submits an application on a separate page followed by a confirmation, the extension marks the
// listing as applied with origin `extension_auto`, shows a notification with Undo, and shows the
// origin in the web app (when served). A newsletter form does nothing; switching the setting off
// turns automatic marking into a one-click suggestion.
test.skip(process.env.E2E_SKIP_BACKEND !== undefined, 'E2E_SKIP_BACKEND is set');

const PORTFOLIO = 'https://portfolio.example.com/jordan-sample';
const LINKEDIN = 'https://www.example.com/in/jordan-sample';

const PROFILE = {
  contact: {
    given_name: 'Jordan',
    family_name: 'Sample',
    email: 'jordan.sample@example.com',
    phone: '+36 1 555 0123',
    address: { street: 'Példa utca 1.', postal_code: '1011', city: 'Budapest', country_code: 'HU' },
  },
  links: { linkedin: LINKEDIN, portfolio: PORTFOLIO, other: [] },
  work_authorisation: { authorised_regions: ['EU'], needs_sponsorship: false, visa_status: '' },
  salary: { amount: { amount_minor: 3_000_000_000, currency: 'HUF' }, period: 'year', negotiable: true },
  notice_period_days: 30,
  notice_period_text: '',
  earliest_start: '2027-02-01',
  relocation: { willing: true, regions: ['HU'] },
  remote_preference: 'hybrid',
  driving_licence: { has: true, categories: ['B'] },
  references: [],
};

interface Info {
  ai_configured: boolean;
  ai_provider: string | null;
}

interface ListingSummary {
  id: string;
  status: string;
  status_origin?: string;
}

interface ListingDetail {
  id: string;
  status: string;
  status_history: { to_status: string; origin?: string }[];
}

async function backendInfo(request: APIRequestContext): Promise<Info> {
  const response = await request.get(`${BACKEND}/api/v1/info`);
  expect(response.status(), 'the backend at E2E_BACKEND_URL answers').toBe(200);
  return (await response.json()) as Info;
}

async function ensureSampleCv(request: APIRequestContext): Promise<boolean> {
  const current = await request.get(`${BACKEND}/api/v1/cv`);
  expect(current.status()).toBe(200);
  const cv = (await current.json()) as { revision: number; is_sample: boolean; document: { basics: { name: string } } };
  if (!cv.is_sample) return cv.document.basics.name === 'Jordan Sample';
  const saved = await request.put(`${BACKEND}/api/v1/cv`, { data: { revision: cv.revision, document: cv.document } });
  expect(saved.status(), 'save the sample as the main CV').toBe(200);
  return true;
}

async function ensureProfile(request: APIRequestContext): Promise<boolean> {
  const current = await request.get(`${BACKEND}/api/v1/profile`);
  expect(current.status()).toBe(200);
  const view = (await current.json()) as { is_default: boolean; profile: { links: { portfolio?: string } } };
  if (!view.is_default) return view.profile.links.portfolio === PORTFOLIO;
  const saved = await request.put(`${BACKEND}/api/v1/profile`, { data: PROFILE });
  expect(saved.status(), 'save the test profile').toBe(204);
  return true;
}

async function pair(worker: Worker, request: APIRequestContext): Promise<string> {
  const created = await request.post(`${BACKEND}/api/v1/tokens`, { data: { name: 'Browser test (auto-applied)' } });
  expect(created.status()).toBe(201);
  const { id, token } = (await created.json()) as { id: string; token: string };
  await worker.evaluate(async ([backendUrl, secret]) => chrome.storage.local.set({ backendUrl, token: secret, autoApplied: true }), [BACKEND, token] as const);
  return id;
}

let rendersPdf = false;
async function expectRendersPdf(request: APIRequestContext): Promise<void> {
  if (rendersPdf) return;
  const file = await request.get(`${BACKEND}/api/v1/autofill/files/main_cv`);
  expect(file.ok() && file.headers()['content-type'] === 'application/pdf', 'the backend renders the main CV PDF').toBe(true);
  rendersPdf = true;
}

let tokenId: string | null = null;

test.beforeEach(async ({ worker, request }) => {
  const info = await backendInfo(request);
  test.skip(info.ai_provider !== null && info.ai_provider !== 'fake', 'runs on the fake AI provider or without AI only');
  test.skip(!(await ensureSampleCv(request)), 'the main CV is not the sample the tests were written for');
  test.skip(!(await ensureProfile(request)), 'the application profile is not the test profile');
  await expectRendersPdf(request);
  tokenId = await pair(worker, request);
});

test.afterEach(async ({ request }) => {
  if (tokenId !== null) await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
  tokenId = null;
});

async function openPage(context: BrowserContext, worker: Worker, url: string): Promise<{ page: Page; tabId: number }> {
  const page = await context.newPage();
  await page.goto(url);
  return { page, tabId: await tabIdOf(worker, url) };
}

async function fill(panel: Page): Promise<void> {
  const application = panel.getByRole('region', { name: 'Application' });
  await application.getByRole('button', { name: /^Fill (application|again)/ }).click();
  await expect(application.getByTestId('autofill-result').or(application.getByTestId('autofill-error'))).toBeVisible({ timeout: 60_000 });
  await expect(application.getByTestId('autofill-error')).toBeHidden();
}

async function sentNotifications(worker: Worker): Promise<string[]> {
  return worker.evaluate(async () => {
    const all = await chrome.notifications.getAll();
    return Object.keys(all).filter((id) => id.startsWith('sent:'));
  });
}

async function lookup(request: APIRequestContext, url: string): Promise<ListingSummary | null> {
  const response = await request.get(`${BACKEND}/api/v1/jobs/listings/lookup`, { params: { url } });
  expect(response.status()).toBe(200);
  const body = (await response.json()) as { listing?: ListingSummary | null };
  return body.listing ?? null;
}

async function detail(request: APIRequestContext, id: string): Promise<ListingDetail> {
  const response = await request.get(`${BACKEND}/api/v1/jobs/listings/${id}`);
  expect(response.status()).toBe(200);
  return (await response.json()) as ListingDetail;
}

test('fill then owner submits: marks applied with origin extension_auto, notifies, web app shows origin, Undo restores', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const url = `${FIXTURES}/apply/greenhouse-style.html?run=${String(Date.now())}`;
  const { page, tabId } = await openPage(context, worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
  const panel = await openPanel(context, extensionId, tabId);
  await fill(panel);

  // The owner submits the form themselves (trusted click).
  await page.bringToFront();
  await page.locator('#submit_app').click();

  await expect(panel.getByTestId('sent-marked')).toBeVisible({ timeout: 15_000 });
  await expect(panel.getByTestId('sent-applied-on')).toContainText('(added automatically)');
  await expect.poll(() => sentNotifications(worker)).not.toEqual([]);
  await expectAccessible(panel, 'panel after automatic mark');

  // Backend recorded status applied with origin extension_auto.
  const found = await lookup(request, url);
  expect(found).not.toBeNull();
  if (found === null) throw new Error('expected listing to be saved');
  expect(found).toMatchObject({ status: 'applied', status_origin: 'extension_auto' });
  const listed = await detail(request, found.id);
  expect(listed.status_history.at(-1)).toMatchObject({ to_status: 'applied', origin: 'extension_auto' });

  // Web app shows "Added automatically..." when served (a full stack; skipped on CI's bare API backend).
  const webApp = await request.get(`${BACKEND}/jobs`);
  if (webApp.ok() && (webApp.headers()['content-type'] ?? '').startsWith('text/html')) {
    const web = await context.newPage();
    await web.goto(`${BACKEND}/jobs?listing=${encodeURIComponent(found.id)}`);
    await expect(web.getByText('Added automatically by the browser extension when you sent the application')).toBeVisible({ timeout: 15_000 });
    await web.close();
  }

  // Undo restores status to saved with origin extension_manual.
  await panel.bringToFront();
  await panel.getByTestId('sent-marked').getByRole('button', { name: 'Undo' }).click();
  await expect(panel.getByTestId('sent-marked')).toContainText('The listing is back to Saved in your tracker.');
  const restored = await detail(request, found.id);
  expect(restored.status).toBe('saved');
  expect(restored.status_history.at(-1)).toMatchObject({ to_status: 'saved', origin: 'extension_manual' });
});

test('newsletter submit on a listing page is ignored; separate application form + confirmation page marks applied', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const url = `${FIXTURES}/sent/listing-with-newsletter.html?run=${String(Date.now())}`;
  const { page, tabId } = await openPage(context, worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
  const panel = await openPanel(context, extensionId, tabId);

  await panel.getByRole('button', { name: 'Save listing' }).click();
  await expect(panel.getByTestId('tracker-status')).toHaveText('Saved');
  const saved = await lookup(request, url);
  expect(saved).not.toBeNull();
  if (saved === null) throw new Error('expected saved listing');

  // Newsletter signup on the job page must NOT mark applied or prompt.
  await page.bringToFront();
  await page.locator('#newsletter-email').fill('jordan.sample@example.com');
  await page.locator('#subscribe-btn').click();
  await expect(page.locator('#newsletter-status')).toHaveText('Subscribed.');
  await page.waitForTimeout(800);
  await expect(panel.getByTestId('sent-marked')).toBeHidden();
  await expect(panel.getByTestId('sent-suggestion')).toBeHidden();
  expect(await sentNotifications(worker)).toEqual([]);
  expect((await detail(request, saved.id)).status).toBe('saved');

  // Navigate to the separate application page in the same tab (remembered listing), submit, land on confirmation.
  await page.locator('#apply-link').click();
  await expect(page).toHaveURL(/\/sent\/apply\.html$/);
  await page.locator('#full_name').fill('Jordan Sample');
  await page.locator('#email').fill('jordan.sample@example.com');
  await page.locator('#phone').fill('+36 1 555 0123');
  await page.locator('#location').fill('Budapest');
  await page.locator('#submit_separate').click();
  await expect(page).toHaveURL(/\/sent\/thanks\.html/);

  await expect(panel.getByTestId('sent-marked')).toBeVisible({ timeout: 15_000 });
  await expect(panel.getByTestId('sent-applied-on')).toContainText('(added automatically)');
  await expect.poll(() => sentNotifications(worker)).not.toEqual([]);
  const after = await detail(request, saved.id);
  expect(after.status).toBe('applied');
  expect(after.status_history.at(-1)).toMatchObject({ to_status: 'applied', origin: 'extension_auto' });
  expect(await lookup(request, url)).toMatchObject({ status: 'applied', status_origin: 'extension_auto' });
});

test('with automatic tracking off in options, submitting a filled form only suggests until accepted', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const options = await context.newPage();
  await options.goto(`chrome-extension://${extensionId}/options.html`);
  const toggle = options.getByRole('switch', { name: /^Add sent applications to the tracker automatically/ });
  await expect(toggle).toBeChecked();
  await toggle.click();
  await expect(toggle).not.toBeChecked();
  await expectAccessible(options, 'options with automatic tracking off');
  await options.close();

  const url = `${FIXTURES}/apply/greenhouse-style.html?run=${String(Date.now())}&auto=off`;
  const { page, tabId } = await openPage(context, worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
  const panel = await openPanel(context, extensionId, tabId);
  await fill(panel);

  await page.bringToFront();
  await page.locator('#submit_app').click();

  const suggestion = panel.getByTestId('sent-suggestion');
  await expect(suggestion).toBeVisible({ timeout: 15_000 });
  await expect(suggestion).toContainText('Did you just apply?');
  await expectAccessible(panel, 'panel showing sent suggestion');

  // Not marked yet in the backend.
  const before = await lookup(request, url);
  expect(before === null || before.status === 'saved').toBe(true);

  // Accepting the suggestion marks it applied with origin extension_manual.
  await suggestion.getByRole('button', { name: 'Mark as applied' }).click();
  await expect(panel.getByTestId('sent-marked')).toBeVisible({ timeout: 15_000 });
  await expect(panel.getByTestId('sent-applied-on')).not.toContainText('(added automatically)');
  const after = await lookup(request, url);
  expect(after).toMatchObject({ status: 'applied', status_origin: 'extension_manual' });
});
