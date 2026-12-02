import type { APIRequestContext } from '@playwright/test';
import answer from '../ai-fixtures/candidate.import_structure.json';
import { expectNoA11yViolations } from '../support/axe';
import { expect, test } from '../support/fixtures';
import { en } from '../support/messages';

const imp = en.cvImport;

// The import's AI fixture (e2e/ai-fixtures/candidate.import_structure.json) is the answer for the
// fictional CV it describes, plus one job it invents. The test saves that CV without the invented
// job, prints it as a PDF through the stack's renderer and imports the PDF: the review keeps the
// CV and leaves the invented job out.
const invented = 'Invented Holdings Ltd.';

type Json = Record<string, unknown>;

/** The answer's object without its absent optional fields (null or ""); `keep` preserves them as "". */
function clean(o: object, keep: readonly string[] = []): Json {
  return Object.fromEntries(
    Object.entries(o).flatMap(([k, v]) => (v === null || v === '' ? (keep.includes(k) ? [[k, '']] : []) : [[k, v]])),
  );
}

/** A CV document with the fixture's content and fresh ids. */
function documentFromAnswer(): Json {
  let n = 0;
  const id = () => `0193b3a4-6f3e-7c2a-9d1e-${(0xe2e100 + ++n).toString(16).padStart(12, '0')}`;
  const items = (list: object[], extra: Json = {}) => list.map((it) => ({ id: id(), ...clean(it), ...extra }));
  return {
    schema_version: 1,
    basics: {
      ...clean(answer.basics, ['headline', 'email', 'phone', 'summary']),
      location: clean(answer.basics.location),
      profiles: answer.basics.profiles.map((p) => clean(p)),
    },
    work: items(answer.work.filter((w) => w.company !== invented), { keywords: [] }),
    education: items(answer.education),
    skills: items(answer.skills),
    projects: items(answer.projects),
    certifications: items(answer.certifications),
    languages: items(answer.languages),
    awards: items(answer.awards),
    publications: items(answer.publications),
    volunteer: items(answer.volunteer),
    interests: items(answer.interests),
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
}

async function aiProvider(request: APIRequestContext): Promise<string | null> {
  const info = await request.get('/api/v1/info');
  return ((await info.json()) as { ai_provider: string | null }).ai_provider;
}

/** Saves a document as the main CV, whatever revision is stored. */
async function saveCv(request: APIRequestContext, document: Json): Promise<number> {
  const current = (await (await request.get('/api/v1/cv')).json()) as { revision: number };
  const saved = await request.put('/api/v1/cv', { data: { revision: current.revision, document } });
  expect(saved.status(), await saved.text()).toBe(200);
  return ((await saved.json()) as { revision: number }).revision;
}

async function saveAs(request: APIRequestContext, name: string): Promise<void> {
  const document = documentFromAnswer();
  (document.basics as Json).name = name;
  document.work = (document.work as Json[]).slice(0, 1);
  await saveCv(request, document);
}

// A fictional JSON Resume (schema v1.0.0).
const jsonResume = {
  basics: { name: 'Robin Példa', label: 'Data Engineer', email: 'robin@example.com' },
  work: [{ name: 'Példa Adat Kft.', position: 'Data Engineer', startDate: '2020-04', highlights: ['Moved nightly batches to streaming.'] }],
  languages: [{ language: 'German', fluency: 'Native speaker' }],
};

test.describe('CV import', () => {
  test('desktop: import a PDF, see what the AI left out, replace the CV', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    const provider = await aiProvider(request);
    test.skip(provider !== null && provider !== 'fake', 'runs on the fake AI provider or without AI only');
    // The PDF of the fixture's CV, from the stack's own renderer.
    await saveCv(request, documentFromAnswer());
    const exported = await request.get('/api/v1/cv/export?format=pdf');
    expect(exported.status()).toBe(200);
    const pdf = await exported.body();
    await saveAs(request, 'E2E Before Import');

    await page.goto('/cv-import');
    await expect(page.getByRole('heading', { level: 1, name: imp.title })).toBeVisible();
    await expectNoA11yViolations(page, 'import page (desktop)');
    await page.locator('input[type="file"]').setInputFiles({ name: 'Jordan Sample CV.pdf', mimeType: 'application/pdf', buffer: pdf });
    await page.getByRole('button', { name: imp.upload.submit }).click();

    if (provider === null) {
      // A stack without AI: a PDF cannot be read, nothing is stored, and the page says why.
      await expect(page.getByText(imp.ai.notConfiguredTitle, { exact: true })).toBeVisible();
      await expectNoA11yViolations(page, 'import without AI (desktop)');
      return;
    }
    await expect(page.getByRole('heading', { level: 1, name: imp.review.title })).toBeVisible();
    const notes = page.getByRole('region', { name: imp.flags.title });
    await expect(notes).toContainText(invented, { timeout: 20_000 });
    await expect(notes).toContainText(imp.flags.codes.organisation_not_found);
    const imported = page.getByRole('region', { name: imp.review.draft });
    await expect(imported).toContainText('Example Payments Ltd.');
    await expect(imported).not.toContainText(invented);
    await expect(page.getByRole('region', { name: imp.review.current })).toContainText('E2E Before Import');
    await expectNoA11yViolations(page, 'import review (desktop)');

    await page.getByRole('radio', { name: imp.review.replace }).check();
    await page.getByRole('button', { name: imp.review.apply }).click();
    await expect(page).toHaveURL(/\/cv$/);
    await expect(page.getByLabel(en.cv.fields.name, { exact: false }).first()).toHaveValue('Jordan Sample');
    // The CV before the import is in the history.
    await page.getByRole('button', { name: en.cv.actions.history }).click();
    const drawer = page.getByRole('dialog', { name: en.cv.revisions.title });
    await expect(drawer.getByRole('article').first()).toContainText('E2E Before Import');
    await page.keyboard.press('Escape');

    // The import is retired: it says so and cannot be applied again.
    await page.goto('/cv-import');
    await expect(page.getByRole('list', { name: imp.list.label }).getByText(imp.status.applied).first()).toBeVisible();
  });

  test('phone: import a JSON Resume and add what is new', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'phone', 'phone layout');
    await saveAs(request, 'E2E Phone Person');
    await page.goto('/cv-import');
    await expect(page.getByRole('heading', { level: 1, name: imp.title })).toBeVisible();
    await expectNoA11yViolations(page, 'import page (phone)');
    await page.locator('input[type="file"]').setInputFiles({
      name: 'robin.json',
      mimeType: 'application/json',
      buffer: Buffer.from(JSON.stringify(jsonResume)),
    });
    await page.getByRole('button', { name: imp.upload.submit }).click();
    await expect(page.getByRole('heading', { level: 1, name: imp.review.title })).toBeVisible();
    await expect(page.getByRole('region', { name: imp.flags.title })).toContainText(imp.flags.codes.level_mapped);
    await expect(page.getByRole('tab', { name: imp.review.draft })).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('tabpanel', { name: imp.review.draft })).toContainText('Példa Adat Kft.');
    await expectNoA11yViolations(page, 'import review (phone)');
    await page.getByRole('tab', { name: imp.review.current }).click();
    await expect(page.getByRole('tabpanel', { name: imp.review.current })).toContainText('E2E Phone Person');

    await expect(page.getByRole('radio', { name: imp.review.merge })).toBeChecked();
    await page.getByRole('button', { name: imp.review.apply }).click();
    await expect(page).toHaveURL(/\/cv$/);
    await expect(page.getByLabel(en.cv.fields.name, { exact: false }).first()).toHaveValue('E2E Phone Person');
    const cv = (await (await request.get('/api/v1/cv')).json()) as { document: { work: { company: string }[] } };
    expect(cv.document.work.map((w) => w.company)).toContain('Példa Adat Kft.');
  });
});
