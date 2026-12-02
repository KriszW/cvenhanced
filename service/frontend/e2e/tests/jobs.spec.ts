import type { APIRequestContext, Page } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill, unique } from '../support/messages';

const jobs = en.jobs;

// A pasted listing (fictional). The AI fixture of the browser-test stack (e2e/ai-fixtures/
// jobs.extract.json) reads this text; one of its requirements is not in it and is dropped.
const listingText = [
  'Junior Platform Engineer',
  'Példa Felhő Kft. – Szeged (hybrid)',
  'Requirements:',
  '2+ years with Linux servers',
  'Basic Terraform knowledge',
  'Nice to have:',
  'Experience with Grafana',
  'You will: Keep our build servers running',
  'We offer:',
  'Free language courses',
  'Application deadline: 2027-01-31',
].join('\n');

async function aiProvider(request: APIRequestContext): Promise<string | null> {
  const info = await request.get('/api/v1/info');
  return ((await info.json()) as { ai_provider: string | null }).ai_provider;
}

/** A listing saved through the API, as the web app's form would save it. */
async function saveListing(request: APIRequestContext, title: string, company = 'Example Kft.'): Promise<string> {
  const response = await request.post('/api/v1/jobs/listings/manual', {
    data: { title, company, description_text: `${title}\n${company}\nA fictional listing for the browser tests.` },
  });
  expect(response.status()).toBe(201);
  return ((await response.json()) as { listing: { id: string } }).listing.id;
}

async function chooseStatus(page: Page, region: string, status: string) {
  const section = page.getByRole('region', { name: region });
  await section.getByRole('combobox', { name: jobs.statusChange.to }).click();
  await page.getByRole('option', { name: status, exact: true }).click();
}

test.describe('job listings', () => {
  test('add a listing by hand and move it through the tracker', async ({ page }) => {
    await page.goto('/jobs');
    await expect(page.getByRole('heading', { level: 1, name: jobs.title })).toBeVisible();
    await expectNoA11yViolations(page, 'job listings');

    await page.getByRole('link', { name: jobs.add }).click();
    await expect(page.getByRole('heading', { level: 1, name: jobs.addPage.title })).toBeVisible();
    await expectNoA11yViolations(page, 'add listing');
    const title = unique('E2E Platform Engineer');
    await page.getByLabel(jobs.form.url).fill(`https://jobs.example.com/${encodeURIComponent(title)}?utm_source=e2e`);
    await page.getByLabel(jobs.form.description).fill(listingText);
    await page.getByRole('textbox', { name: jobs.form.title }).fill(title);
    await page.getByRole('textbox', { name: jobs.form.company }).fill('Példa Felhő Kft.');
    await page.getByLabel(jobs.form.requirements).fill('2+ years with Linux servers\nBasic Terraform knowledge');
    await page.getByRole('button', { name: jobs.addPage.save }).click();

    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
    await expect(page.getByRole('region', { name: jobs.detail.sections.requirements })).toContainText('Basic Terraform knowledge');
    await expect(page.getByRole('region', { name: jobs.slot.tailorTitle })).toBeVisible();
    await expectNoA11yViolations(page, 'listing');

    await chooseStatus(page, jobs.statusChange.title, en.jobs.status.applied);
    await page.getByRole('region', { name: jobs.statusChange.title }).getByRole('button', { name: jobs.statusChange.save }).click();
    const history = page.getByRole('region', { name: jobs.history.title });
    await expect(history).toContainText(fill(jobs.history.moved, { from: jobs.status.saved, to: jobs.status.applied }));

    const notes = page.getByRole('region', { name: jobs.notes.title });
    await notes.getByLabel(jobs.notes.label).fill('Call Anna on Monday.');
    await notes.getByRole('button', { name: jobs.notes.save }).click();
    await expect(notes.getByRole('button', { name: jobs.notes.save })).toBeDisabled();
    await page.reload();
    await expect(page.getByRole('region', { name: jobs.notes.title }).getByLabel(jobs.notes.label)).toHaveValue('Call Anna on Monday.');

    // Archived listings leave "archived" only by a restore.
    await chooseStatus(page, jobs.statusChange.title, jobs.status.archived);
    await page.getByRole('region', { name: jobs.statusChange.title }).getByRole('button', { name: jobs.statusChange.save }).click();
    const restore = page.getByRole('region', { name: jobs.statusChange.restoreTitle });
    await expect(restore).toContainText(jobs.statusChange.archivedNote);
    await expectNoA11yViolations(page, 'archived listing');
    await chooseStatus(page, jobs.statusChange.restoreTitle, jobs.status.interviewing);
    await restore.getByRole('button', { name: jobs.statusChange.restore }).click();
    await expect(history).toContainText(fill(jobs.history.moved, { from: jobs.status.archived, to: jobs.status.interviewing }));

    await page.getByRole('link', { name: jobs.detail.back }).click();
    const row = page.getByRole('listitem', { name: title });
    await expect(row).toContainText(jobs.status.interviewing);
  });

  test('the board moves a card with the keyboard', async ({ page, request }) => {
    const title = unique('E2E Board Card');
    await saveListing(request, title);
    await page.goto(`/jobs?view=board&q=${encodeURIComponent(title)}`);
    const board = page.getByRole('region', { name: jobs.board.label });
    const saved = board.getByRole('region', { name: jobs.status.saved, exact: true });
    await expect(saved.getByRole('listitem', { name: title })).toBeVisible();
    await expectNoA11yViolations(page, 'board');

    await saved.getByRole('button', { name: fill(jobs.board.moveLabel, { title }) }).focus();
    await page.keyboard.press('Enter');
    const first = page.getByRole('menuitem', { name: fill(jobs.board.moveTo, { status: jobs.status.applied }) });
    await expect(first).toBeFocused();
    await expectNoA11yViolations(page, 'move menu');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await expect(page.getByRole('menuitem', { name: fill(jobs.board.moveTo, { status: jobs.status.offer }) })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(board.getByRole('region', { name: jobs.status.offer, exact: true }).getByRole('listitem', { name: title })).toBeVisible();
    await expect(saved.getByRole('listitem', { name: title })).toHaveCount(0);
  });

  test('search ignores case and accents', async ({ page, request }) => {
    const tag = unique('Árvíztűrő').split(' ')[1] ?? '';
    const title = `Backend Fejlesztő ${tag}`;
    await saveListing(request, title, 'Minta Zrt.');
    await page.goto('/jobs?tab=all');
    await page.getByRole('searchbox', { name: jobs.search.label }).fill(`FEJLESZTO ${tag}`);
    await expect(page.getByRole('listitem', { name: title })).toBeVisible();
    await page.getByRole('searchbox', { name: jobs.search.label }).fill(`nothing-like-this-${tag}`);
    await expect(page.getByText(jobs.list.noMatch)).toBeVisible();
  });

  test('desktop: the light theme passes the accessibility check, every status colour included', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    const tag = unique('E2E Colours');
    let last = '';
    for (const status of ['saved', 'applied', 'interviewing', 'offer', 'rejected', 'withdrawn', 'archived'] as const) {
      last = await saveListing(request, `${tag} ${status}`);
      if (status !== 'saved') {
        const moved = await request.post(`/api/v1/jobs/listings/${last}/status`, { data: { status } });
        expect(moved.status()).toBe(204);
      }
    }
    await page.goto('/jobs');
    await page.getByRole('button', { name: en.common.shell.toLight }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
    await page.goto(`/jobs?tab=all&q=${encodeURIComponent(tag)}`);
    await expect(page.getByRole('listitem')).toHaveCount(7);
    await expectNoA11yViolations(page, 'listings (light)');
    await page.goto(`/jobs?view=board&q=${encodeURIComponent(tag)}`);
    await expect(page.getByRole('region', { name: jobs.board.label }).getByRole('listitem')).toHaveCount(6);
    await expectNoA11yViolations(page, 'board (light)');
    await page.goto(`/jobs?listing=${last}`);
    await expect(page.getByRole('region', { name: jobs.statusChange.restoreTitle })).toBeVisible();
    await expectNoA11yViolations(page, 'archived listing (light)');
    await page.getByRole('button', { name: en.common.shell.toDark }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  });

  test('extract a pasted listing with AI, then refine it', async ({ page, request }) => {
    const provider = await aiProvider(request);
    // Browser tests never send text to a real AI provider: they run on the fake one (fixtures) or
    // check the notice of a stack without AI.
    test.skip(provider !== null && provider !== 'fake', 'runs on the fake AI provider or without AI only');
    await page.goto('/jobs?new=1');
    await page.getByLabel(jobs.form.description).fill(listingText);
    await page.getByRole('button', { name: jobs.addPage.extract }).click();

    if (provider === null) {
      // A stack without an AI key (CI's browser-test stack): the owner is told how to set it up.
      await expect(page.getByText(jobs.ai.notConfiguredTitle, { exact: true })).toBeVisible();
      await expect(page.getByRole('link', { name: jobs.ai.openAbout })).toHaveAttribute('href', '/about');
      await expectNoA11yViolations(page, 'AI not configured');
      return;
    }
    await expect(page.getByText(jobs.addPage.extracted)).toBeVisible();
    await expect(page.getByText(fill(jobs.refine.dropped_one, { count: '1' }))).toBeVisible();
    await expect(page.getByRole('textbox', { name: jobs.form.title })).toHaveValue('Junior Platform Engineer');
    await expect(page.getByLabel(jobs.form.requirements)).toHaveValue('2+ years with Linux servers\nBasic Terraform knowledge');
    await expectNoA11yViolations(page, 'extracted listing');

    // The fixture's title is the same in every run: make this one distinct before saving.
    const title = unique('Junior Platform Engineer');
    await page.getByRole('textbox', { name: jobs.form.title }).fill(title);
    await page.getByRole('button', { name: jobs.addPage.save }).click();
    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
    await expect(page.getByRole('region', { name: jobs.detail.sections.niceToHave })).toContainText('Experience with Grafana');
    await expect(page.getByRole('region', { name: jobs.detail.sections.extraInfo })).toContainText('2027-01-31');

    await page.getByRole('button', { name: jobs.refine.button }).click();
    await expect(page.getByText(fill(jobs.refine.dropped_one, { count: '1' }))).toBeVisible();
    await expectNoA11yViolations(page, 'refined listing');
  });

  test("the extension's capture is saved once and found again by its page", async ({ request }) => {
    const created = await request.post('/api/v1/tokens', { data: { name: unique('E2E extension') } });
    expect(created.status()).toBe(201);
    const token = ((await created.json()) as { token: string }).token;
    const headers = { Authorization: `Bearer ${token}`, Origin: 'chrome-extension://abcdefghijklmnop' };
    const page = `https://careers.example.org/jobs/${encodeURIComponent(unique('e2e'))}`;
    const capture = {
      url: `${page}?utm_source=e2e`,
      canonical_url: page,
      source: 'generic',
      detection: 'json_ld',
      title: 'Site Reliability Engineer',
      company: 'Example Kft.',
      employment_type: 'full_time',
      workplace_type: 'remote',
      description_text: 'Site Reliability Engineer\nExample Kft.\nRequirements: on-call experience',
      requirements: ['on-call experience'],
      nice_to_have: [],
      responsibilities: [],
      benefits: [],
      extra_info: [{ label: 'validThrough', value: '2027-01-31T00:00:00.000Z' }],
      language: 'en',
      posted_at: '2026-11-20T08:00:00.000Z',
      confidence: 0.95,
      captured_at: new Date().toISOString(),
    };
    const first = await request.post('/api/v1/jobs/listings', { data: capture, headers });
    expect(first.status()).toBe(201);
    const again = await request.post('/api/v1/jobs/listings', {
      data: { ...capture, url: `${page}/`, requirements: ['on-call experience', 'Terraform'] },
      headers,
    });
    expect(again.status()).toBe(200);
    const merged = (await again.json()) as { created: boolean; listing: { id: string; requirements: string[] } };
    expect(merged.created).toBe(false);
    expect(merged.listing.requirements).toEqual(['on-call experience', 'Terraform']);

    const lookup = await request.get(`/api/v1/jobs/listings/lookup?url=${encodeURIComponent(`${page}#apply`)}`, { headers });
    expect(lookup.status()).toBe(200);
    expect(((await lookup.json()) as { listing?: { id: string; status: string } }).listing).toMatchObject({
      id: merged.listing.id,
      status: 'saved',
    });
  });
});
