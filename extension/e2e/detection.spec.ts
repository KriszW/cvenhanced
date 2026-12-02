import type { Page } from '@playwright/test';
import { badgeText, expect, expectAccessible, FIXTURES, openPanel, tabIdOf, test } from './fixtures';

test('a job page gets the badge, and the side panel shows the listing', async ({ context, worker, extensionId }) => {
  const url = `${FIXTURES}/careers/jsonld-only.html`;
  const page = await context.newPage();
  await page.goto(url);
  const tabId = await tabIdOf(worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');

  const panel = await openPanel(context, extensionId, tabId);
  await expect(panel.getByTestId('listing-title')).toHaveText('QA Engineer');
  await expect(panel.getByTestId('listing-company')).toHaveText('Copperleaf Studio');
  const requirements = panel.getByTestId('listing-requirements');
  await expect(requirements.getByText('Two years in software testing.')).toBeVisible();
  await expect(requirements.getByText('Patience with touch screens.')).toBeVisible();
  await expect(panel.getByTestId('listing-responsibilities').getByText('Automate regression tests.')).toBeVisible();
  await expect(panel.getByRole('heading', { name: 'CV', exact: true })).toBeVisible();
  await expect(panel.getByRole('heading', { name: 'Application' })).toBeVisible();
  await expectAccessible(panel);
});

test('the generic detector finds a career page without structured data', async ({ context, worker, extensionId }) => {
  const url = `${FIXTURES}/careers/backend-engineer.html`;
  const page = await context.newPage();
  await page.goto(url);
  const tabId = await tabIdOf(worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');

  const panel = await openPanel(context, extensionId, tabId);
  await expect(panel.getByTestId('listing-title')).toHaveText('Backend Engineer (Go)');
  await expect(panel.getByTestId('listing-company')).toHaveText('Pinecrest Data');
  await expect(panel.getByTestId('listing-requirements').getByText('Good knowledge of PostgreSQL.')).toBeVisible();
  await expect(panel.getByText('Other site', { exact: true })).toBeVisible();
});

test('news, blog and shop pages get no badge', async ({ context, worker, extensionId }) => {
  const urls = [`${FIXTURES}/news/labour-market.html`, `${FIXTURES}/blog/first-interview.html`, `${FIXTURES}/shop/developer-keyboard.html`];
  const pages: Page[] = [];
  for (const url of urls) {
    const page = await context.newPage();
    await page.goto(url);
    pages.push(page);
  }
  const tabIds = await Promise.all(urls.map((url) => tabIdOf(worker, url)));
  // The content script checks again 1.5 s and 4 s after load; wait past both.
  await pages[0]?.waitForTimeout(4_500);
  for (const tabId of tabIds) expect(await badgeText(worker, tabId)).toBe('');

  // The empty state, its accessibility, and "Scan this page" forcing the generic reader.
  const panel = await openPanel(context, extensionId, tabIds[0] ?? -1);
  await expect(panel.getByText('No job listing found on this page')).toBeVisible();
  await expect(panel.getByRole('button', { name: 'Extract with AI' })).toBeDisabled();
  await expectAccessible(panel);
  await panel.getByRole('button', { name: 'Scan this page' }).click();
  await expect(panel.getByTestId('listing-title')).toHaveText('Regional hiring slows as manufacturers wait for orders');
  await expect(panel.getByText(/may not be a job listing/)).toBeVisible();
  // A weak forced guess sets no badge either.
  expect(await badgeText(worker, tabIds[0] ?? -1)).toBe('');

  // The same tab, navigated to a listing, does get the badge: the detector is alive.
  await pages[1]?.goto(`${FIXTURES}/careers/backend-engineer.html`);
  await expect.poll(() => badgeText(worker, tabIds[1] ?? -1)).toBe('JOB');
});

test('the badge follows single-page navigation', async ({ context, worker }) => {
  const page = await context.newPage();
  await page.goto(`${FIXTURES}/spa/board.html?job=1`);
  const tabId = await tabIdOf(worker, `${FIXTURES}/spa/board.html?job=1`);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');

  await page.getByRole('link', { name: 'Back to the list' }).click();
  await expect(page).toHaveURL(`${FIXTURES}/spa/board.html`);
  await expect.poll(() => badgeText(worker, tabId)).toBe('');

  await page.getByRole('link', { name: 'Data Engineer' }).click();
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
});

test('the user corrects a field and the panel keeps it', async ({ context, worker, extensionId }) => {
  const url = `${FIXTURES}/careers/backend-engineer.html`;
  const page = await context.newPage();
  await page.goto(url);
  const tabId = await tabIdOf(worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');

  const panel = await openPanel(context, extensionId, tabId);
  await panel.getByRole('button', { name: 'Edit' }).click();
  await panel.getByRole('textbox', { name: 'Title' }).fill('Senior Backend Engineer (Go)');
  await panel.getByRole('button', { name: 'Save changes' }).click();
  await expect(panel.getByTestId('listing-title')).toHaveText('Senior Backend Engineer (Go)');
  await expect(panel.getByText('Edited by you')).toBeVisible();

  await panel.reload();
  await expect(panel.getByTestId('listing-title')).toHaveText('Senior Backend Engineer (Go)');
});

test('the options page speaks Hungarian when chosen', async ({ context, extensionId }) => {
  const options = await context.newPage();
  await options.goto(`chrome-extension://${extensionId}/options.html`);
  await options.getByLabel('Interface language').first().click();
  await options.getByRole('option', { name: 'Magyar' }).click();
  await expect(options.getByRole('heading', { name: 'CVEnhanced beállítások' })).toBeVisible();
  await expect(options).toHaveTitle('CVEnhanced beállítások');
});