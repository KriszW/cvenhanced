import type { APIRequestContext, Page } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill, unique } from '../support/messages';
import sampleCv from '../support/sample-cv.json';

const an = en.answers;
const pageUrl = 'https://careers.example.com/apply/e2e';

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

async function openLibrary(page: Page, desktop: boolean): Promise<void> {
  if (desktop) {
    await page.goto('/');
    await page.getByRole('navigation', { name: en.common.shell.mainNavigation }).getByRole('link', { name: an.nav.title }).click();
  } else {
    await page.goto('/answers');
  }
  await expect(page.getByRole('heading', { level: 1, name: an.title })).toBeVisible();
}

interface Fill {
  key: string;
  action: string;
  value?: string;
  source: string;
  needs_review: boolean;
  sensitive: boolean;
  sensitive_category?: string;
  reason_code?: string;
  answer_id?: string;
}

test.describe('the answer library', () => {
  test('add, find, edit and remove an answer; a sensitive question is refused', async ({ page }, testInfo) => {
    const question = unique('E2E what draws you to the');
    const token = question.split(' ').at(-1) ?? question;
    await openLibrary(page, testInfo.project.name === 'desktop');
    const how = page.getByRole('region', { name: an.how.title });
    await expect(how).toContainText(an.how.never.sensitive);
    await expect(how).toContainText(an.how.never.submit);
    await expectNoA11yViolations(page, 'answer library');

    await page.getByRole('button', { name: an.add, exact: true }).click();
    let dialog = page.getByRole('dialog', { name: an.form.addTitle });
    await dialog.getByRole('textbox', { name: an.form.question }).fill(question);
    await dialog.getByRole('textbox', { name: an.form.answer }).fill('Calm, observable payment services.');
    await dialog.getByRole('combobox', { name: an.form.language }).click();
    await page.getByRole('option', { name: 'English', exact: true }).click();
    await expectNoA11yViolations(page, 'add an answer');
    await dialog.getByRole('button', { name: an.form.save }).click();
    await expect(dialog).toBeHidden();

    // Search finds it by a word of the question.
    await page.getByRole('searchbox', { name: an.search.label }).fill(token);
    const list = page.getByRole('list', { name: an.list.label });
    await expect(list.getByRole('listitem')).toHaveCount(1);
    const row = list.getByRole('listitem', { name: question });
    await expect(row).toContainText(an.list.manual);
    await expect(row).toContainText(an.list.neverUsed);

    await row.getByRole('button', { name: fill(an.list.editLabel, { question }) }).click();
    dialog = page.getByRole('dialog', { name: an.form.editTitle });
    await expect(dialog.getByRole('textbox', { name: an.form.answer })).toHaveValue('Calm, observable payment services.');
    await dialog.getByRole('textbox', { name: an.form.answer }).fill('Payment services that stay calm under load.');
    await dialog.getByRole('button', { name: an.form.save }).click();
    await expect(dialog).toBeHidden();
    await expect(row).toContainText('Payment services that stay calm under load.');

    await row.getByRole('button', { name: fill(an.list.retireLabel, { question }) }).click();
    dialog = page.getByRole('dialog', { name: an.retire.title });
    await expectNoA11yViolations(page, 'remove an answer');
    await dialog.getByRole('button', { name: an.retire.confirm }).click();
    await expect(page.getByText(an.list.noMatch)).toBeVisible();

    // Autofill never answers sensitive questions, so the library does not keep an answer to one.
    await page.getByRole('button', { name: an.add, exact: true }).click();
    dialog = page.getByRole('dialog', { name: an.form.addTitle });
    await dialog.getByRole('textbox', { name: an.form.question }).fill('What is your gender?');
    await dialog.getByRole('textbox', { name: an.form.answer }).fill('Prefer not to say');
    await dialog.getByRole('button', { name: an.form.save }).click();
    await expect(dialog.getByText(en.errors.status.AUTOFILL_SENSITIVE_QUESTION)).toBeVisible();
    await expectNoA11yViolations(page, 'sensitive question refused');
  });

  test('a fill plan reuses what the extension saved and leaves sensitive questions to the owner', async ({ page, request }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'API flow, checked once');
    const provider = await aiProvider(request);
    // Browser tests never send a CV to a real AI provider.
    test.skip(provider !== null && provider !== 'fake', 'runs on the fake AI provider or without AI only');
    await saveMainCv(request);
    const question = unique('E2E what would you bring to the team of');
    const token = question.split(' ').at(-1) ?? question;

    // The extension's Save answers: the sensitive answer is dropped, never stored.
    const learned = await request.post('/api/v1/autofill/answers/learn', {
      data: {
        page_url: pageUrl,
        language: 'en',
        items: [
          { question, answer: 'Calm, observable Go services.', field_type: 'textarea', was_ai_draft: false },
          { question: 'Gender', answer: 'Female', field_type: 'select', was_ai_draft: false },
        ],
      },
    });
    expect(learned.status()).toBe(200);
    expect(await learned.json()).toMatchObject({ created: 1, dropped_sensitive: 1 });

    const planned = await request.post('/api/v1/autofill/plans', {
      data: {
        page_url: pageUrl,
        page_title: 'Apply',
        language: 'en',
        fields: [
          { key: 'f1', label: question, type: 'textarea', required: true },
          {
            key: 'f2',
            label: 'Gender',
            type: 'select',
            required: false,
            options: [
              { value: 'f', label: 'Female' },
              { value: 'm', label: 'Male' },
              { value: 'x', label: 'Prefer not to say' },
            ],
          },
          { key: 'f3', label: 'Email', type: 'email', required: true },
          { key: 'f4', label: 'Describe a project you are proud of.', type: 'textarea', required: false },
          { key: 'f5', label: 'CV', type: 'file', required: true, accept: '.pdf,.docx' },
        ],
      },
    });
    expect(planned.status()).toBe(201);
    const plan = (await planned.json()) as { fills: Fill[]; file?: { kind: string }; ai_status: string };
    const [library, gender, email, open, cv] = plan.fills;
    expect(library).toMatchObject({ key: 'f1', action: 'set', source: 'answer_library', value: 'Calm, observable Go services.' });
    expect(gender).toMatchObject({ key: 'f2', action: 'skip', sensitive: true, sensitive_category: 'gender', reason_code: 'SENSITIVE_QUESTION' });
    expect(gender?.value).toBeUndefined();
    expect(email).toMatchObject({ key: 'f3', action: 'set' });
    expect(cv).toMatchObject({ key: 'f5', action: 'attach_file', source: 'cv' });
    expect(plan.file?.kind).toBe('main_cv');
    if (provider === 'fake') {
      expect(plan.ai_status).toBe('used');
      expect(open).toMatchObject({ key: 'f4', action: 'set', source: 'ai_draft', needs_review: true });
    } else {
      expect(plan.ai_status).toBe('not_configured');
      expect(open).toMatchObject({ key: 'f4', action: 'skip', reason_code: 'AI_NOT_CONFIGURED' });
    }
    const file = await request.get('/api/v1/autofill/files/main_cv');
    expect(file.status()).toBe(200);
    expect(file.headers()['content-type']).toBe('application/pdf');
    expect((await file.body()).subarray(0, 5).toString()).toBe('%PDF-');

    // The library shows where the answer came from and that the plan used it.
    await openLibrary(page, true);
    await page.getByRole('searchbox', { name: an.search.label }).fill(token);
    const list = page.getByRole('list', { name: an.list.label });
    await expect(list.getByRole('listitem')).toHaveCount(1);
    const row = list.getByRole('listitem', { name: question });
    await expect(row).toContainText(an.list.learned);
    await expect(row).toContainText(fill(an.list.learnedOn, { host: 'careers.example.com' }));
    await expect(row).toContainText(an.list.used_one);
    await expectNoA11yViolations(page, 'learned answer');
  });
});
