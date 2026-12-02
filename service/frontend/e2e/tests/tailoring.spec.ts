import type { APIRequestContext, Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill } from '../support/messages';
import sampleCv from '../support/sample-cv.json';

const tl = en.tailoring;

// The listing the AI fixtures of the browser-test stack (e2e/ai-fixtures/tailoring.tailor.json
// and tailoring.cover_letter.json) were written for, with the sample CV (support/sample-cv.json,
// the backend's sample) as the main CV: the fixtures reference its item ids. Fictional (D-24).
const listing = {
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  language: 'en',
  description_text: [
    'Senior Go Engineer',
    'Example Systems Kft.',
    'We build payment services.',
    'Requirements:',
    'Go and PostgreSQL in production',
    'Kubernetes',
    'Rust',
  ].join('\n'),
  requirements: ['Go and PostgreSQL in production', 'Kubernetes', 'Rust'],
};
const filename = 'Jordan Sample - Example Systems Kft - Senior Go Engineer';

async function aiProvider(request: APIRequestContext): Promise<string | null> {
  const info = await request.get('/api/v1/info');
  return ((await info.json()) as { ai_provider: string | null }).ai_provider;
}

/** Saves the sample CV as the main CV (whatever the other specs left there). */
async function saveMainCv(request: APIRequestContext): Promise<void> {
  const current = await request.get('/api/v1/cv');
  expect(current.status()).toBe(200);
  const { revision } = (await current.json()) as { revision: number };
  const saved = await request.put('/api/v1/cv', { data: { revision, document: sampleCv } });
  expect(saved.status(), 'save the sample as the main CV').toBe(200);
}

async function saveListing(request: APIRequestContext): Promise<string> {
  const response = await request.post('/api/v1/jobs/listings/manual', { data: listing });
  expect(response.status()).toBe(201);
  return ((await response.json()) as { listing: { id: string } }).listing.id;
}

async function openTab(page: Page, name: string) {
  await page.getByRole('tab', { name }).click();
  await expect(page.getByRole('tab', { name })).toHaveAttribute('aria-selected', 'true');
}

async function download(page: Page, region: ReturnType<Page['getByRole']>, button: string): Promise<{ name: string; head: string }> {
  const pending = page.waitForEvent('download');
  await region.getByRole('button', { name: button }).click();
  const file = await pending;
  const head = (await readFile(await file.path())).subarray(0, 5).toString();
  return { name: file.suggestedFilename(), head };
}

test.describe('tailored CVs', () => {
  test('tailor the CV from a listing, check it, download it, write and edit a cover letter', async ({ page, request }) => {
    test.setTimeout(120_000);
    const provider = await aiProvider(request);
    // Browser tests never send a CV to a real AI provider: they run on the fake one (fixtures) or
    // check the notice of a stack without AI.
    test.skip(provider !== null && provider !== 'fake', 'runs on the fake AI provider or without AI only');
    await saveMainCv(request);
    const listingId = await saveListing(request);

    // On the listing's page, the tailoring feature's slot: the keyword match needs no AI.
    await page.goto(`/jobs?listing=${listingId}`);
    const slot = page.getByRole('region', { name: tl.slot.title });
    await expect(slot).toHaveAttribute('data-slot', 'jobs.listing.actions');
    await expect(slot.getByRole('group', { name: tl.slot.matched, exact: true })).toContainText('PostgreSQL');
    await expect(slot.getByRole('group', { name: tl.slot.missing, exact: true })).toContainText('Rust');
    await expectNoA11yViolations(page, 'listing with Tailor CV');
    await slot.getByRole('button', { name: tl.slot.submit }).click();

    if (provider === null) {
      // A stack without an AI key (CI's browser-test stack): nothing is started, the owner is told how to set it up.
      await expect(slot.getByText(tl.ai.notConfiguredTitle, { exact: true })).toBeVisible();
      await expect(slot.getByRole('link', { name: tl.ai.openAbout })).toHaveAttribute('href', '/about');
      await expectNoA11yViolations(page, 'tailoring without AI');
      return;
    }

    // The tailoring's page follows the background job until the result is there.
    await expect(page).toHaveURL(/\/tailoring\?id=/);
    const id = new URL(page.url()).searchParams.get('id') ?? '';
    await expect(page.getByRole('heading', { level: 1, name: listing.title })).toBeVisible();
    // The fixture inflates a number, renames a company and adds a skill the CV lacks: all three reverted.
    await expect(page.getByText(fill(tl.detail.honesty_other, { count: '3' }))).toBeVisible({ timeout: 30_000 });
    const preview = page.frameLocator(`iframe[title="${tl.preview.frameTitle}"]`);
    await expect(preview.getByRole('heading', { level: 1, name: 'Jordan Sample' })).toBeVisible();
    await expect(preview.getByText('cutting p95 latency by 40%')).toBeVisible();
    await expect(preview.getByText('Sample Logistics Kft.')).toBeVisible();
    await expect(preview.getByText('Example Studio')).toHaveCount(0);
    await expectNoA11yViolations(page, 'tailored CV');

    const main = page.getByRole('main');
    const pdf = await download(page, main, tl.downloads.pdf);
    expect(pdf).toEqual({ name: `${filename}.pdf`, head: '%PDF-' });
    const docx = await download(page, main, tl.downloads.docx);
    expect(docx.name).toBe(`${filename}.docx`);
    expect(docx.head.slice(0, 2)).toBe('PK');
    const exported = await request.get(`/api/v1/tailorings/${id}/export?format=docx&template=compact`);
    expect(exported.status()).toBe(200);
    expect(exported.headers()['content-type']).toBe('application/vnd.openxmlformats-officedocument.wordprocessingml.document');

    // Match and honesty: the score, the requirements with evidence, what was reverted and why.
    await page.getByRole('button', { name: tl.detail.showHonesty }).click();
    await expect(page.getByRole('tab', { name: tl.detail.tabs.match })).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('meter', { name: tl.match.score })).toHaveAttribute('aria-valuenow', '75');
    await expect(page.getByRole('region', { name: tl.match.requirements })).toContainText('Senior Backend Engineer, Example Payments Ltd.');
    const reverted = page.getByRole('list', { name: tl.honesty.title });
    await expect(reverted.getByRole('listitem')).toHaveCount(3);
    await expect(reverted).toContainText(tl.honesty.rules.new_number);
    await expect(reverted).toContainText(tl.honesty.rules.fixed_field);
    await expect(reverted).toContainText(fill(tl.honesty.proposed, { text: 'Sample Logistics Zrt.' }));
    await expect(reverted).toContainText(tl.honesty.rules.skill_not_in_cv);
    await expectNoA11yViolations(page, 'match and honesty');

    await openTab(page, tl.detail.tabs.compare);
    await expect(page.getByRole('article', { name: 'Developer intern, Example Studio' })).toContainText(tl.compare.leftOut);
    await expectNoA11yViolations(page, 'compare');

    // The cover letter: written in the background, a sentence with an invented number removed.
    await openTab(page, tl.detail.tabs.letter);
    await page.getByRole('button', { name: tl.letter.write }).click();
    const body = page.getByRole('textbox', { name: tl.letter.paragraphs });
    await expect(body).toBeVisible({ timeout: 30_000 });
    await expect(body).toHaveValue(/cutting p95 latency by 40%\./);
    await expect(body).not.toHaveValue(/15 engineers/);
    await expect(page.getByRole('region', { name: tl.honesty.letterTitle })).toContainText('I also led a team of 15 engineers.');
    await expectNoA11yViolations(page, 'cover letter');
    await body.fill(`${await body.inputValue()}\n\nThank you for your time.`);
    await page.getByRole('button', { name: tl.letter.save }).click();
    await expect(page.getByText(tl.letter.saved)).toBeVisible();
    await expect(page.getByRole('textbox', { name: tl.letter.paragraphs })).toHaveValue(/Thank you for your time\.$/);
    const letterRegion = page.getByRole('region', { name: tl.letter.editTitle });
    const letter = await download(page, letterRegion, tl.downloads.pdf);
    expect(letter).toEqual({ name: `${filename} - Cover letter.pdf`, head: '%PDF-' });
    const letterDocx = await request.get(`/api/v1/tailorings/${id}/cover-letter/export?format=docx`);
    expect(letterDocx.status()).toBe(200);

    // The owner's own edit of the tailored CV is kept (and survives a reload).
    await openTab(page, tl.detail.tabs.cv);
    const editor = page.getByRole('region', { name: tl.editor.title });
    const summary = editor.getByRole('textbox', { name: tl.editor.summary });
    await summary.fill('Backend engineer who builds payment services in Go and PostgreSQL.');
    await expect(editor.getByText(tl.editor.unsaved)).toBeVisible();
    await editor.getByRole('button', { name: tl.editor.save }).click();
    await expect(page.getByText(tl.editor.saved)).toBeVisible();
    await expect(preview.getByText('Backend engineer who builds payment services in Go and PostgreSQL.')).toBeVisible();
    await page.reload();
    await expect(page.getByRole('region', { name: tl.editor.title }).getByRole('textbox', { name: tl.editor.summary })).toHaveValue(
      'Backend engineer who builds payment services in Go and PostgreSQL.',
    );

    // The list of every tailoring has this one.
    await page.goto('/tailoring');
    await expect(page.getByRole('heading', { level: 1, name: tl.title })).toBeVisible();
    await expect(page.getByRole('list', { name: tl.list.label }).getByRole('link', { name: listing.title }).first()).toBeVisible();
    await expectNoA11yViolations(page, 'tailored CVs');
  });
});
