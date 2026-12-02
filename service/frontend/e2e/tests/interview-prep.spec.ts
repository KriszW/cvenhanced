import type { APIRequestContext, Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill } from '../support/messages';
import sampleCv from '../support/sample-cv.json';

const tl = en.tailoring;
const prep = tl.prep;

// The listing the AI fixtures of the browser-test stack were written for (e2e/ai-fixtures:
// tailoring.tailor.json and tailoring.interview_prep.json reference the sample CV's item ids). The
// preparation's fixture inflates one number and presents the Rust gap as experience once: both
// dropped. Fictional (D-24).
const listing = {
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  language: 'en',
  description_text: ['Senior Go Engineer', 'Example Systems Kft.', 'Requirements:', 'Go and PostgreSQL in production', 'Kubernetes', 'Rust'].join('\n'),
  requirements: ['Go and PostgreSQL in production', 'Kubernetes', 'Rust'],
};
const filename = 'Jordan Sample - Example Systems Kft - Senior Go Engineer - Interview preparation';

async function aiProvider(request: APIRequestContext): Promise<string | null> {
  const info = await request.get('/api/v1/info');
  return ((await info.json()) as { ai_provider: string | null }).ai_provider;
}

/** A ready tailoring of the sample CV for the listing above, made through the API and the job. */
async function readyTailoring(request: APIRequestContext): Promise<string> {
  const current = await request.get('/api/v1/cv');
  const { revision } = (await current.json()) as { revision: number };
  expect((await request.put('/api/v1/cv', { data: { revision, document: sampleCv } })).status(), 'save the sample CV').toBe(200);
  const saved = await request.post('/api/v1/jobs/listings/manual', { data: listing });
  expect(saved.status()).toBe(201);
  const listingId = ((await saved.json()) as { listing: { id: string } }).listing.id;
  const created = await request.post('/api/v1/tailorings', { data: { listing_id: listingId } });
  expect(created.status()).toBe(202);
  const id = ((await created.json()) as { id: string }).id;
  await expect
    .poll(async () => ((await (await request.get(`/api/v1/tailorings/${id}`)).json()) as { status: string }).status, { timeout: 30_000 })
    .toBe('ready');
  return id;
}

async function openPrepTab(page: Page, id: string) {
  await page.goto(`/tailoring?id=${id}`);
  await page.getByRole('tab', { name: tl.detail.tabs.prep }).click();
  await expect(page.getByRole('tab', { name: tl.detail.tabs.prep })).toHaveAttribute('aria-selected', 'true');
}

async function noWiderThanTheScreen(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow, 'the page is no wider than the screen').toBeLessThanOrEqual(1);
}

test.describe('interview preparation', () => {
  test('prepare, check the honesty report, practise, keep notes and download', async ({ page, request }) => {
    test.setTimeout(150_000);
    const provider = await aiProvider(request);
    test.skip(provider !== 'fake', 'runs on the fake AI provider (the no-AI test below covers a stack without AI)');
    const id = await readyTailoring(request);

    await openPrepTab(page, id);
    const top = page.getByRole('region', { name: prep.title, exact: true });
    await expect(top.getByRole('button', { name: prep.generate })).toBeVisible();
    await expectNoA11yViolations(page, 'interview prep before any');
    await top.getByRole('checkbox', { name: prep.categories.technical }).check();
    await top.getByRole('button', { name: prep.generate }).click();

    // The background job writes it; the page follows it until it is ready.
    const questions = page.getByRole('region', { name: prep.questionsTitle, exact: true });
    await expect(questions).toBeVisible({ timeout: 30_000 });
    await expect(questions.getByText(fill(prep.questionCount_other, { count: '8' }))).toBeVisible();
    await expect(questions.getByText(fill(prep.honesty_other, { count: '2' }))).toBeVisible();
    await questions.getByRole('button', { name: prep.showHonesty }).click();
    const dropped = questions.getByRole('list', { name: prep.droppedTitle });
    await expect(dropped.getByRole('listitem')).toHaveCount(2);
    await expect(dropped).toContainText(prep.rules.new_number);
    await expect(dropped).toContainText(fill(prep.dropped, { text: 'Cut p95 latency by 60% in the first month.' }));
    await expect(dropped).toContainText(prep.rules.gap_claimed);
    await expect(dropped).toContainText(fill(prep.dropped, { text: 'I have shipped Rust services.' }));
    await expectNoA11yViolations(page, 'interview prep ready');
    await noWiderThanTheScreen(page);

    // A question: why they ask, the talking points with the CV entries, the outline; the gap's honest framing.
    const technical = page.getByRole('region', { name: prep.categories.technical });
    await technical.getByRole('button', { name: 'How did you make the card payment API faster?' }).click();
    await expect(technical.getByText('The team owns latency-sensitive payment services.')).toBeVisible();
    await expect(technical.getByText(fill(prep.from, { items: 'Senior Backend Engineer, Example Payments Ltd.' }))).toBeVisible();
    await expect(technical.getByText(/Result: p95 latency down by 40%\./)).toBeVisible();
    await expect(technical).not.toContainText('60%');
    const gap = page.getByRole('region', { name: prep.categories.gap });
    await gap.getByRole('button', { name: 'The team writes Rust. How would you get up to speed?' }).click();
    await expect(gap.getByText(fill(prep.gapRequirement, { requirement: 'Rust' }))).toBeVisible();
    await expect(gap.getByText(/^I have not used Rust in production;/)).toBeVisible();
    await expect(gap).not.toContainText('I have shipped Rust services.');

    // The owner's notes save on their own and survive a reload.
    const fasterApi = technical.getByRole('region', { name: 'How did you make the card payment API faster?' });
    const notes = fasterApi.getByRole('textbox', { name: prep.notes });
    const savedNotes = page.waitForResponse((r) => r.url().endsWith('/notes') && r.request().method() === 'PUT');
    await notes.fill('Start with the 40% story, then the design.');
    await expect(fasterApi.getByText(prep.notesStatus.unsaved)).toBeVisible();
    expect((await savedNotes).status()).toBe(200);
    await expect(fasterApi.getByText(prep.notesStatus.saved)).toBeVisible();
    await expectNoA11yViolations(page, 'interview prep with notes');

    // The checklist keeps its ticks.
    const checklist = page.getByRole('region', { name: prep.checklist, exact: true });
    const step = checklist.getByRole('checkbox', { name: 'Test the video call.' });
    const savedTick = page.waitForResponse((r) => r.url().endsWith('/interview-prep/checklist') && r.request().method() === 'PUT');
    await step.check();
    expect((await savedTick).status()).toBe(200);

    await openPrepTab(page, id);
    const reloaded = page.getByRole('region', { name: prep.categories.technical });
    await reloaded.getByRole('button', { name: 'How did you make the card payment API faster?' }).click();
    await expect(reloaded.getByRole('region', { name: 'How did you make the card payment API faster?' }).getByRole('textbox', { name: prep.notes })).toHaveValue(
      'Start with the 40% story, then the design.',
    );
    await expect(page.getByRole('region', { name: prep.checklist, exact: true }).getByRole('checkbox', { name: 'Test the video call.' })).toBeChecked();

    // Practice mode: one question at a time, the outline hidden until asked for, the arrow keys move.
    await page.getByRole('region', { name: prep.questionsTitle, exact: true }).getByRole('button', { name: prep.practice.start }).click();
    const practice = page.getByRole('region', { name: prep.practice.title });
    await expect(practice.getByText(fill(prep.practice.position, { current: '1', total: '8' }))).toBeVisible();
    await expect(practice.getByRole('heading', { level: 3, name: 'Walk me through your CV.' })).toBeVisible();
    const show = practice.getByRole('button', { name: prep.practice.show });
    await expect(show).toHaveAttribute('aria-expanded', 'false');
    await expect(practice.getByText(fill(prep.from, { items: 'Backend Developer, Sample Logistics Kft.; Senior Backend Engineer, Example Payments Ltd.' }))).toBeHidden();
    await expectNoA11yViolations(page, 'practice mode');
    await show.click();
    await expect(practice.getByText(fill(prep.from, { items: 'Backend Developer, Sample Logistics Kft.; Senior Backend Engineer, Example Payments Ltd.' }))).toBeVisible();
    await practice.getByRole('button', { name: prep.practice.next }).click();
    await expect(practice.getByText(fill(prep.practice.position, { current: '2', total: '8' }))).toBeVisible();
    const second = practice.getByRole('heading', { level: 3, name: 'How did you make the card payment API faster?' });
    await expect(second).toBeFocused();
    await expect(practice.getByRole('button', { name: prep.practice.show })).toHaveAttribute('aria-expanded', 'false');
    await page.keyboard.press('ArrowRight');
    await expect(practice.getByText(fill(prep.practice.position, { current: '3', total: '8' }))).toBeVisible();
    await page.keyboard.press('ArrowLeft');
    await expect(second).toBeVisible();
    await expectNoA11yViolations(page, 'practice mode, next question');
    await noWiderThanTheScreen(page);
    await practice.getByRole('button', { name: prep.practice.end }).click();

    // Downloads, named after the listing, in the preparation's language.
    const pending = page.waitForEvent('download');
    await page.getByRole('region', { name: prep.questionsTitle, exact: true }).getByRole('button', { name: tl.downloads.pdf }).click();
    const file = await pending;
    expect(file.suggestedFilename()).toBe(`${filename}.pdf`);
    expect((await readFile(await file.path())).subarray(0, 5).toString()).toBe('%PDF-');
    const docx = await request.get(`/api/v1/tailorings/${id}/interview-prep/export?format=docx`);
    expect(docx.status()).toBe(200);
    expect(docx.headers()['content-disposition']).toContain(`${filename}.docx`);
  });

  test('without AI the basic set stands in', async ({ page, request }) => {
    const provider = await aiProvider(request);
    test.skip(provider !== null, 'runs on a stack without AI');
    // A tailoring can only be made with AI: this test needs one made before the AI went away (the
    // local run starts the stack with fixtures, runs the suite, then restarts it without AI).
    const list = await request.get('/api/v1/tailorings?limit=100');
    const items = ((await list.json()) as { items: { id: string; status: string; listing_title: string }[] }).items;
    let ready: { id: string } | undefined;
    for (const t of items.filter((t) => t.status === 'ready' && t.listing_title === listing.title)) {
      const latest = (await (await request.get(`/api/v1/tailorings/${t.id}/interview-prep`)).json()) as { version_count: number };
      if (latest.version_count === 0) {
        ready = t;
        break;
      }
    }
    test.skip(ready === undefined, 'needs a ready tailoring without a preparation, made while AI was set up');
    if (!ready) return;

    await openPrepTab(page, ready.id);
    await expect(page.getByRole('region', { name: prep.title, exact: true }).getByText(tl.ai.notConfiguredTitle, { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: prep.generate })).toHaveCount(0);
    const basic = page.getByRole('region', { name: prep.basic.title });
    await expect(basic).toBeVisible();
    const technical = page.getByRole('region', { name: prep.categories.technical });
    const question = fill(prep.basic.questions.experience_with, { requirement: 'Go and PostgreSQL in production' });
    await technical.getByRole('button', { name: question }).click();
    const answer = technical.getByRole('region', { name: question });
    await expect(answer.getByText('Senior Backend Engineer, Example Payments Ltd.')).toBeVisible();
    await expect(answer.getByText(prep.basic.hints.pick_an_example)).toBeVisible();
    await expect(page.getByRole('region', { name: prep.categories.gap }).getByRole('button', { name: fill(prep.basic.questions.gap, { requirement: 'Rust' }) })).toBeVisible();
    await expect(page.getByRole('region', { name: prep.askThem })).toContainText(prep.basic.ask.first_months);
    await expectNoA11yViolations(page, 'basic interview prep');
    await noWiderThanTheScreen(page);

    await basic.getByRole('button', { name: prep.practice.start }).click();
    const practice = page.getByRole('region', { name: prep.practice.title });
    await expect(practice.getByRole('heading', { level: 3, name: question })).toBeVisible();
    await practice.getByRole('button', { name: prep.practice.show }).click();
    await expect(practice.getByText(prep.basic.hints.pick_an_example)).toBeVisible();
    await expectNoA11yViolations(page, 'basic practice mode');
  });
});
