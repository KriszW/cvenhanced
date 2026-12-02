import type { APIRequestContext, Page } from '@playwright/test';
import { expectNoA11yViolations } from '../support/axe';
import { expect, test } from '../support/fixtures';
import { en, fill } from '../support/messages';

const sug = en.cvSuggestions;

// The suggestions' AI fixture (e2e/ai-fixtures/candidate.suggest.json) names this job by its id:
// a placeholder proposal for its first bullet point, a proposal with an invented number for the
// second (removed by the backend), and one for the summary.
const jobId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c0e2e01';
const document = {
  schema_version: 1,
  basics: {
    name: 'Kim Példa',
    headline: 'Mobile Developer',
    email: 'kim.pelda@example.com',
    phone: '',
    location: { city: 'Szeged', country_code: 'HU' },
    profiles: [],
    summary: 'I build apps.',
  },
  work: [
    {
      id: jobId,
      company: 'Példa Mobil Kft.',
      position: 'Mobile Developer',
      start_date: '2020-02',
      highlights: ['Made the app releases faster.', 'Answered support tickets.'],
      keywords: [],
    },
  ],
  education: [],
  skills: [],
  projects: [],
  certifications: [],
  languages: [],
  awards: [],
  publications: [],
  volunteer: [],
  interests: [],
  custom_sections: [],
  layout: {
    template_id: 'ats_classic',
    section_order: [],
    hidden_sections: [],
    accent: 'teal',
    photo_visible: false,
    page_size: 'A4',
    font_scale: 'normal',
    language: 'en',
  },
};

async function saveDocument(request: APIRequestContext): Promise<void> {
  const current = (await (await request.get('/api/v1/cv')).json()) as { revision: number };
  const saved = await request.put('/api/v1/cv', { data: { revision: current.revision, document } });
  expect(saved.status(), await saved.text()).toBe(200);
}

async function aiProvider(request: APIRequestContext): Promise<string | null> {
  const info = await request.get('/api/v1/info');
  return ((await info.json()) as { ai_provider: string | null }).ai_provider;
}

async function analyse(page: Page) {
  await page.goto('/cv-suggestions');
  await expect(page.getByRole('heading', { level: 1, name: sug.title })).toBeVisible();
  await page.getByRole('button', { name: new RegExp(`^(${sug.run}|${sug.runAgain})$`) }).click();
  const checks = page.getByRole('region', { name: sug.checks.title });
  await expect(checks.getByText(sug.codes.missing_phone)).toBeVisible();
  return checks;
}

test.describe('Improve my CV', () => {
  // An analysis sends the CV to the AI provider: never to a real one from a test.
  test.beforeEach(async ({ request }) => {
    const provider = await aiProvider(request);
    test.skip(provider !== null && provider !== 'fake', 'runs on the fake AI provider or without AI only');
  });

  test('desktop: fill a placeholder and accept a suggestion, dismiss another; the editor shows it', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    const provider = await aiProvider(request);
    await saveDocument(request);
    await analyse(page);
    if (provider === null) {
      await expect(page.getByText(sug.ai.notConfiguredTitle)).toBeVisible();
      await expectNoA11yViolations(page, 'suggestions without AI');
      return;
    }
    const suggestions = page.getByRole('region', { name: sug.suggestions.title });
    await expect(suggestions).toBeVisible({ timeout: 20_000 });
    await expect(page.getByText(fill(sug.ai.dropped_one, { count: '1' }))).toBeVisible();
    await expectNoA11yViolations(page, 'suggestions (desktop)');

    const metric = suggestions.getByRole('article').filter({ hasText: 'Made the app releases faster.' });
    const text = metric.getByRole('textbox', { name: sug.item.text });
    await expect(text).toHaveValue('Cut the release time of the mobile app by [X%] with automated store uploads.');
    const accept = metric.getByRole('button', { name: sug.item.accept });
    await expect(accept).toBeDisabled();
    const final = 'Cut the release time of the mobile app by 60% with automated store uploads.';
    await text.fill(final);
    await expect(accept).toBeEnabled();
    await accept.click();
    await expect(metric.getByText(sug.item.accepted)).toBeVisible();

    const summary = suggestions.getByRole('article').filter({ hasText: 'I build apps.' });
    await summary.getByRole('button', { name: sug.item.dismiss }).click();
    await expect(summary.getByText(sug.item.dismissed)).toBeVisible();

    await page.goto('/cv');
    await expect(page.getByRole('heading', { level: 1, name: en.cv.title })).toBeVisible();
    const frame = page.getByTitle(en.cv.preview.frameTitle);
    await expect.poll(async () => (await frame.getAttribute('srcdoc')) ?? '').toContain(final);
    const cv = (await (await request.get('/api/v1/cv')).json()) as { document: { basics: { summary: string } } };
    expect(cv.document.basics.summary).toBe('I build apps.');
  });

  test('phone: the checks come at once', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'phone', 'phone layout');
    await saveDocument(request);
    const checks = await analyse(page);
    await expect(checks.getByRole('article').first()).toBeVisible();
    await expectNoA11yViolations(page, 'suggestions (phone)');
  });

  test('desktop: the page passes the accessibility check in the light theme', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    await saveDocument(request);
    await analyse(page);
    await page.getByRole('button', { name: en.common.shell.toLight }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
    await expectNoA11yViolations(page, 'suggestions (light)');
    await page.goto('/cv-import');
    await expect(page.getByRole('heading', { level: 1, name: en.cvImport.title })).toBeVisible();
    await expectNoA11yViolations(page, 'import page (light)');
    await page.getByRole('button', { name: en.common.shell.toDark }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  });
});