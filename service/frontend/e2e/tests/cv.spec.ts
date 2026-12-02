import type { Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill, unique } from '../support/messages';

// A 1×1 PNG (a stand-in photo).
const photoPng = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=',
  'base64',
);

/** Waits until the editor says everything is saved. */
async function saved(page: Page) {
  const prefix = fill(en.cv.status.savedAt, { time: '' }).trim();
  await expect(
    page.getByRole('status').filter({ hasText: new RegExp(`^(${prefix}|${en.cv.status.saved})`) }),
  ).toBeVisible({
    timeout: 15_000,
  });
}

async function openEditor(page: Page) {
  await page.goto('/cv');
  await expect(page.getByRole('heading', { level: 1, name: en.cv.title })).toBeVisible();
  await expect(page.getByLabel(en.cv.fields.name, { exact: false }).first()).toBeVisible();
}

test.describe('main CV', () => {
  test('desktop: edit, the preview follows the save, download PDF and DOCX', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    await openEditor(page);
    // A fresh stack shows the sample; start from a valid name either way.
    const headline = unique('Staff Engineer');
    await page.getByLabel(en.cv.fields.name, { exact: false }).first().fill('Jordan Sample');
    await page.getByLabel(en.cv.fields.headline, { exact: false }).fill(headline);
    await saved(page);
    await expect(page.getByText(en.cv.sample.title)).toBeHidden();

    // The preview is the saved CV's HTML in a sandboxed srcdoc frame.
    const frame = page.getByTitle(en.cv.preview.frameTitle);
    await expect(frame).toHaveAttribute('sandbox', '');
    await expect.poll(async () => (await frame.getAttribute('srcdoc')) ?? '').toContain(headline);
    await expect(
      page
        .frameLocator(`iframe[title="${en.cv.preview.frameTitle}"]`)
        .getByRole('heading', { level: 1, name: 'Jordan Sample' }),
    ).toBeVisible();
    await expectNoA11yViolations(page, 'cv editor (desktop)');

    // Downloads through the API: content types and real files.
    const pdf = await page.request.get('/api/v1/cv/export?format=pdf');
    expect(pdf.status()).toBe(200);
    expect(pdf.headers()['content-type']).toBe('application/pdf');
    const pdfBody = await pdf.body();
    expect(pdfBody.subarray(0, 5).toString()).toBe('%PDF-');
    expect(pdf.headers()['content-disposition']).toContain('Jordan Sample - CV.pdf');
    const docx = await page.request.get('/api/v1/cv/export?format=docx&template=compact');
    expect(docx.status()).toBe(200);
    expect(docx.headers()['content-type']).toBe(
      'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    );
    expect((await docx.body()).subarray(0, 2).toString()).toBe('PK');

    // And through the buttons, as the owner does.
    const pdfDownload = page.waitForEvent('download');
    await page.getByRole('button', { name: en.cv.actions.downloadPdf }).click();
    const file = await pdfDownload;
    expect(file.suggestedFilename()).toBe('Jordan Sample - CV.pdf');
    const path = await file.path();
    expect((await readFile(path)).subarray(0, 5).toString()).toBe('%PDF-');
    const docxDownload = page.waitForEvent('download');
    await page.getByRole('button', { name: en.cv.actions.downloadDocx }).click();
    expect((await docxDownload).suggestedFilename()).toBe('Jordan Sample - CV.docx');

    // The PDF preview: a blob: URL in a frame (the app's CSP allows blob: frames).
    await page.getByRole('button', { name: en.cv.actions.pdfPreview }).click();
    const dialog = page.getByRole('dialog', { name: en.cv.preview.pdfTitle });
    await expect(dialog.getByTitle(en.cv.preview.pdfFrameTitle)).toHaveAttribute('src', /^blob:/);
    await dialog.getByRole('button', { name: en.common.actions.close }).click();
    await expect(dialog).toBeHidden();
  });

  test('desktop: template, photo and history', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    await openEditor(page);
    await page.getByLabel(en.cv.fields.name, { exact: false }).first().fill('Jordan Sample');

    await page.getByRole('button', { name: en.cv.sections.layout }).click();
    await page.getByRole('radio', { name: new RegExp(en.cv.templates.modern_two_column.name) }).check();
    await page.getByRole('radio', { name: en.cv.accents.plum }).check();
    await saved(page);
    const frame = page.getByTitle(en.cv.preview.frameTitle);
    await expect.poll(async () => (await frame.getAttribute('srcdoc')) ?? '').toContain('t-modern_two_column');

    // Photo: uploaded, shown in the preview, removed.
    await page.locator('input[type="file"]').setInputFiles({ name: 'me.png', mimeType: 'image/png', buffer: photoPng });
    await expect(page.getByRole('img', { name: en.cv.photo.alt })).toBeVisible();
    await expect.poll(async () => (await frame.getAttribute('srcdoc')) ?? '').toContain('data:image/jpeg;base64,');
    const photo = await page.request.get('/api/v1/cv/photo');
    expect(photo.headers()['content-type']).toBe('image/jpeg');
    await page.getByRole('button', { name: en.cv.photo.remove }).click();
    await expect(page.getByRole('button', { name: en.cv.photo.upload })).toBeVisible();
    await expect.poll(async () => (await frame.getAttribute('srcdoc')) ?? '').not.toContain('data:image/jpeg;base64,');

    // History: the version before the photo was removed comes back with it.
    await page.getByRole('button', { name: en.cv.actions.history }).click();
    const drawer = page.getByRole('dialog', { name: en.cv.revisions.title });
    await expect(drawer.getByRole('article').first()).toBeVisible();
    await expectNoA11yViolations(page, 'history drawer');
    await drawer.getByRole('button', { name: en.cv.revisions.restore }).first().click();
    await expect(drawer).toBeHidden();
    await expect(page.getByRole('button', { name: en.cv.photo.replace })).toBeVisible();

    // Back to the default template, so the other specs see the plain layout.
    await page.getByRole('button', { name: en.cv.sections.layout }).click();
    await page.getByRole('radio', { name: new RegExp(en.cv.templates.ats_classic.name) }).check();
    await saved(page);
  });

  test('desktop: the editor and the profile pass the accessibility check in the light theme', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    await openEditor(page);
    await page.getByRole('button', { name: en.common.shell.toLight }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
    await page.getByRole('button', { name: en.cv.sections.layout }).click();
    await expectNoA11yViolations(page, 'cv editor (light)');
    await page.goto('/profile');
    await expect(page.getByRole('heading', { level: 1, name: en.profile.title })).toBeVisible();
    await expectNoA11yViolations(page, 'profile (light)');
    await page.getByRole('button', { name: en.common.shell.toDark }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  });

  test('phone: the editor and the preview are tabs', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'phone', 'phone layout');
    await openEditor(page);
    await expect(page.getByRole('tab', { name: en.cv.tabs.edit })).toHaveAttribute('aria-selected', 'true');
    await expectNoA11yViolations(page, 'cv editor (phone)');
    await page.getByRole('tab', { name: en.cv.tabs.preview }).click();
    await expect(page.getByTitle(en.cv.preview.frameTitle)).toBeVisible();
    await expectNoA11yViolations(page, 'cv preview (phone)');
  });
});
