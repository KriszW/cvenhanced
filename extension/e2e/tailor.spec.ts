import type { APIRequestContext, Page, Worker } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { BACKEND, badgeText, expect, expectAccessible, FIXTURES, openPanel, tabIdOf, test, useChromeDownloads } from './fixtures';

// The one-click flow against a real backend (README.md, "Browser tests"): save, tailor, download,
// cover letter, mark as applied, and the web app's view of it. The AI part runs only on the fake
// provider (service/frontend/e2e/ai-fixtures, written for the backend's sample CV); a backend
// without AI checks the keyword match instead. Browser tests never send a CV to a real provider.
test.skip(process.env.E2E_SKIP_BACKEND !== undefined, 'E2E_SKIP_BACKEND is set');

const FILE_BASE = 'Jordan Sample - Example Systems Kft - Senior Go Engineer';

interface Info {
  ai_configured: boolean;
  ai_provider: string | null;
}

async function backendInfo(request: APIRequestContext): Promise<Info> {
  const response = await request.get(`${BACKEND}/api/v1/info`);
  expect(response.status(), 'the backend at E2E_BACKEND_URL answers').toBe(200);
  return (await response.json()) as Info;
}

/** Creates a token as the owner (local-owner mode), as the web app's Settings page does, and stores it in the extension. */
async function pair(worker: Worker, request: APIRequestContext): Promise<string> {
  const created = await request.post(`${BACKEND}/api/v1/tokens`, { data: { name: 'Browser test (tailoring)' } });
  expect(created.status()).toBe(201);
  const { id, token } = (await created.json()) as { id: string; token: string };
  await worker.evaluate(async ([backendUrl, secret]) => chrome.storage.local.set({ backendUrl, token: secret }), [BACKEND, token] as const);
  return id;
}

/**
 * The fake AI's tailoring answer names the sample CV's items, so the main CV must be the sample:
 * saved as it is when nothing is saved yet. A main CV that is not the sample is never replaced.
 */
async function ensureSampleCv(request: APIRequestContext): Promise<boolean> {
  const current = await request.get(`${BACKEND}/api/v1/cv`);
  expect(current.status()).toBe(200);
  const cv = (await current.json()) as { revision: number; is_sample: boolean; document: { basics: { name: string } } };
  if (!cv.is_sample) return cv.document.basics.name === 'Jordan Sample';
  const saved = await request.put(`${BACKEND}/api/v1/cv`, { data: { revision: cv.revision, document: cv.document } });
  expect(saved.status(), 'save the sample as the main CV').toBe(200);
  return true;
}

/** A job page under an address of its own, so every run saves a new listing. */
async function openJobPage(page: Page, worker: Worker): Promise<{ url: string; tabId: number }> {
  const url = `${FIXTURES}/careers/senior-go-engineer.html?run=${String(Date.now())}`;
  await page.goto(url);
  const tabId = await tabIdOf(worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
  return { url, tabId };
}

interface DownloadItem {
  filename: string;
  state: string;
  mime: string;
}

/** The completed download saved under exactly this name in the profile's downloads folder. */
async function downloaded(worker: Worker, folder: string, name: string): Promise<DownloadItem> {
  const expected = join(folder, name);
  const find = (): Promise<DownloadItem | null> =>
    worker.evaluate(async (path) => {
      const [found] = await chrome.downloads.search({ filename: path, state: 'complete' });
      return found === undefined ? null : { filename: found.filename, state: found.state, mime: found.mime };
    }, expected);
  await expect.poll(find, `a completed download at ${expected}`).not.toBeNull();
  const item = await find();
  if (item === null) throw new Error(`no download at ${expected}`);
  return item;
}

async function fileHead(path: string): Promise<string> {
  return (await readFile(path)).subarray(0, 5).toString('latin1');
}

test('one click: tailor the CV for a listing, download it, write a letter, mark as applied', async ({ context, worker, extensionId, request, downloadsDir }) => {
  test.setTimeout(150_000);
  const info = await backendInfo(request);
  test.skip(info.ai_provider !== 'fake', 'the AI flow runs on the fake AI provider only (stack with -AiFixtures)');
  test.skip(!(await ensureSampleCv(request)), 'the main CV is not the sample the AI fixtures were written for');
  const tokenId = await pair(worker, request);
  await useChromeDownloads(context);

  const jobPage = await context.newPage();
  const { url, tabId } = await openJobPage(jobPage, worker);
  const panel = await openPanel(context, extensionId, tabId);
  await expect(panel.getByTestId('listing-title')).toHaveText('Senior Go Engineer');
  await expect(panel.getByTestId('tracker-status')).toHaveText('Not saved in CVEnhanced');
  const cv = panel.getByRole('region', { name: 'CV' });
  await expect(cv.getByRole('combobox', { name: 'CV language' })).toHaveValue("The listing's (English)");
  await expectAccessible(panel, 'panel with a listing, before tailoring');

  // The one click.
  await cv.getByRole('button', { name: 'Tailor CV' }).click();
  await expect(cv.getByTestId('tailoring-progress').or(cv.getByTestId('tailoring-result'))).toBeVisible();
  const result = cv.getByTestId('tailoring-result');
  await expect(result).toBeVisible({ timeout: 60_000 });
  await expect(result.getByTestId('match-score')).toHaveText('75%');
  await expect(result.getByRole('progressbar', { name: 'Match score' })).toHaveAttribute('aria-valuenow', '75');
  // The fixture inflates a number, renames a company and adds a skill the CV lacks: all three reverted.
  await expect(result.getByTestId('honesty')).toHaveText('3 AI changes were reverted to keep your CV truthful.');
  await expect(result.getByTestId('requirement-coverage')).toContainText('Go and PostgreSQL in production');
  await expect(result.getByTestId('gaps')).toContainText('Rust');
  await expect(result.getByTestId('tailored-preview')).toContainText('cutting p95 latency by 40%');
  await expect(panel.getByTestId('tracker-status')).toHaveText('Saved');
  await expect(panel.getByTestId('tracker-tailored')).toHaveText('Tailored');
  await expectAccessible(panel, 'panel with the tailored CV');

  // Downloads: the worker fetches with the token and saves under the backend's name.
  await result.getByRole('button', { name: 'Download PDF' }).click();
  await expect(result.getByTestId('download-done')).toHaveText(`Saved to your downloads: ${FILE_BASE}.pdf`);
  const pdf = await downloaded(worker, downloadsDir, `${FILE_BASE}.pdf`);
  expect(pdf.mime).toBe('application/pdf');
  expect(await fileHead(pdf.filename)).toBe('%PDF-');

  await result.getByRole('button', { name: 'Download DOCX' }).click();
  await expect(result.getByTestId('download-done')).toHaveText(`Saved to your downloads: ${FILE_BASE}.docx`);
  const docx = await downloaded(worker, downloadsDir, `${FILE_BASE}.docx`);
  expect((await fileHead(docx.filename)).slice(0, 2)).toBe('PK');

  // The cover letter: written in the background, then downloaded.
  const letter = result.getByTestId('cover-letter');
  await letter.getByRole('button', { name: 'Write a cover letter' }).click();
  await letter.getByRole('button', { name: 'Letter PDF' }).click({ timeout: 60_000 });
  await expect(result.getByTestId('download-done')).toHaveText(`Saved to your downloads: ${FILE_BASE} - Cover letter.pdf`);
  expect(await fileHead((await downloaded(worker, downloadsDir, `${FILE_BASE} - Cover letter.pdf`)).filename)).toBe('%PDF-');

  // The web app opens on this tailoring.
  const webUrl = await result.getByTestId('open-web-app').getAttribute('href');
  expect(webUrl).toMatch(new RegExp(`^${BACKEND}/tailoring\\?id=[0-9a-f-]{36}$`));
  const web = await context.newPage();
  await web.goto(webUrl ?? '');
  await expect(web.getByRole('heading', { level: 1, name: 'Senior Go Engineer' })).toBeVisible();

  // The tracker: mark as applied, and the web app shows it.
  await panel.bringToFront();
  await panel.getByRole('button', { name: 'Mark as applied' }).click();
  await expect(panel.getByTestId('tracker-status')).toHaveText(/^Applied on /);
  const lookup = await request.get(`${BACKEND}/api/v1/jobs/listings/lookup`, { params: { url } });
  const { listing } = (await lookup.json()) as { listing: { id: string; status: string } };
  expect(listing.status).toBe('applied');
  await web.goto(`${BACKEND}/jobs?listing=${listing.id}`);
  await expect(web.getByRole('heading', { level: 1, name: 'Senior Go Engineer' })).toBeVisible();
  await expect(web.getByText('Status', { exact: true }).locator('..')).toContainText('Applied');

  await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
});

test('the worker follows a tailoring with the panel closed, and notifies when it is ready', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const info = await backendInfo(request);
  test.skip(info.ai_provider !== 'fake', 'the AI flow runs on the fake AI provider only (stack with -AiFixtures)');
  test.skip(!(await ensureSampleCv(request)), 'the main CV is not the sample the AI fixtures were written for');
  const tokenId = await pair(worker, request);

  const jobPage = await context.newPage();
  const { tabId } = await openJobPage(jobPage, worker);
  const panel = await openPanel(context, extensionId, tabId);
  await panel.getByRole('region', { name: 'CV' }).getByRole('button', { name: 'Tailor CV' }).click();
  await expect(panel.getByTestId('tailoring-progress')).toBeVisible();
  // The panel shows progress as soon as it is clicked; the worker stores the job once the backend answered.
  await expect
    .poll(() =>
      worker.evaluate(async () => {
        const stored: { tailoringJobs?: object } = await chrome.storage.local.get('tailoringJobs');
        return Object.keys(stored.tailoringJobs ?? {});
      }),
    )
    .toHaveLength(1);
  await panel.close();

  // Nobody shows the listing any more: the worker's notification says it is ready.
  await expect
    .poll(async () => worker.evaluate(async () => Object.keys(await chrome.notifications.getAll())), { timeout: 60_000 })
    .toEqual([expect.stringMatching(/^tailoring:[0-9a-f-]{36}$/)]);
  expect(await worker.evaluate(async () => chrome.storage.local.get('tailoringJobs'))).toEqual({});

  // Opened again, the panel shows the result.
  const again = await openPanel(context, extensionId, tabId);
  await expect(again.getByTestId('tailoring-result')).toBeVisible();
  await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
});

test('Extract with AI reads a page the detector did not recognise, for the user to check', async ({ context, worker, extensionId, request }) => {
  const info = await backendInfo(request);
  test.skip(info.ai_provider !== 'fake', 'runs on the fake AI provider only (stack with -AiFixtures)');
  const tokenId = await pair(worker, request);

  const url = `${FIXTURES}/news/platform-team.html`;
  const page = await context.newPage();
  await page.goto(url);
  const tabId = await tabIdOf(worker, url);
  const panel = await openPanel(context, extensionId, tabId);
  await expect(panel.getByText('No job listing found on this page')).toBeVisible();
  await panel.getByRole('button', { name: 'Extract with AI' }).click();

  const review = panel.getByTestId('extract-review');
  await expect(review.getByText('Check what the AI read')).toBeVisible({ timeout: 30_000 });
  await expect(review.getByRole('textbox', { name: 'Title' })).toHaveValue('Junior Platform Engineer');
  await expect(review.getByRole('textbox', { name: 'Company' })).toHaveValue('Példa Felhő Kft.');
  await expect(review.getByRole('textbox', { name: 'Requirements' })).toHaveValue('2+ years with Linux servers\nBasic Terraform knowledge\nA driving licence');
  await expectAccessible(panel, 'Extract with AI review');
  await review.getByRole('button', { name: 'Use these fields' }).click();

  await expect(panel.getByTestId('listing-title')).toHaveText('Junior Platform Engineer');
  await expect(panel.getByText('Edited by you')).toBeVisible();
  await expect(panel.getByTestId('tracker-status')).toHaveText('Not saved in CVEnhanced');
  await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
});

test('without AI: the keyword match, and how to set AI up', async ({ context, worker, extensionId, request }) => {
  const info = await backendInfo(request);
  test.skip(info.ai_configured, 'needs a backend without AI (a stack started without -AiFixtures and without keys)');
  const tokenId = await pair(worker, request);

  const jobPage = await context.newPage();
  const { tabId } = await openJobPage(jobPage, worker);
  const panel = await openPanel(context, extensionId, tabId);
  const cv = panel.getByRole('region', { name: 'CV' });
  const notice = cv.getByTestId('ai-not-configured');
  await expect(notice).toContainText('AI is not set up');
  await expect(notice.getByRole('link', { name: 'How AI is set up (web app)' })).toHaveAttribute('href', `${BACKEND}/about`);
  await cv.getByRole('button', { name: 'Save and check the keyword match' }).click();

  await expect(panel.getByTestId('tracker-status')).toHaveText('Saved');
  const preview = cv.getByTestId('match-preview').or(cv.getByTestId('main-cv-missing'));
  await expect(preview).toBeVisible();
  if (await cv.getByTestId('match-preview').isVisible()) {
    await expect(cv.getByTestId('match-preview-matched')).toContainText('PostgreSQL');
    await expect(cv.getByTestId('match-preview-missing')).toContainText('Rust');
  }
  await expectAccessible(panel, 'panel without AI');
  await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
});
