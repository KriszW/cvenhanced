import { resolve } from 'node:path';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en } from '../support/messages';
import sampleCv from '../support/sample-cv.json';

const cvFile = resolve(__dirname, 'fixtures/cv.pdf');
const defaultTerms = [
  { term: 'golang', kind: 'skill' },
  { term: 'go developer', kind: 'role' },
  { term: 'backend developer', kind: 'role' },
  { term: 'software engineer', kind: 'role' },
  { term: 'full stack developer', kind: 'role' },
];

test.describe('search profile', () => {
  test('suggests terms from the stored Main CV and saves selected terms', async ({ page, request, isMobile }) => {
    test.skip(isMobile, 'shares one backend search profile; tested once on desktop');
    expect((await request.put('/api/v1/search-profile', { data: { terms: [{ term: 'golang', kind: 'skill' }] } })).status()).toBe(
      200,
    );
    const current = await request.get('/api/v1/cv');
    expect(current.ok()).toBeTruthy();
    const { revision } = (await current.json()) as { revision: number };
    expect((await request.put('/api/v1/cv', { data: { revision, document: sampleCv } })).status()).toBe(200);

    try {
      await page.goto('/search-profile');
      await expect(page.getByRole('heading', { level: 1, name: en.searchProfile.title })).toBeVisible();
      await expect(page.getByTestId('terms-skill').getByText('golang')).toBeVisible();

      await page.getByTestId('suggest-from-main-cv').click();
      const suggestions = page.getByTestId('cv-suggestions');
      await expect(suggestions).toBeVisible();
      await expectNoA11yViolations(page, 'search profile main CV suggestions');

      const checkboxes = suggestions.getByRole('checkbox', { checked: true });
      const count = await checkboxes.count();
      expect(count).toBeGreaterThan(0);
      await page.getByRole('button', { name: new RegExp(`^Add ${count} selected`) }).click();
      await page.getByRole('button', { name: en.searchProfile.save.submit }).click();
      await expect(page.getByTestId('saved')).toHaveText(en.searchProfile.save.saved);
    } finally {
      await request.put('/api/v1/search-profile', { data: { terms: defaultTerms } });
    }
  });

  test('uploads a CV file to extract role and skill suggestions', async ({ page, isMobile }) => {
    test.skip(!isMobile, 'phone coverage for CV upload suggestions');
    await page.goto('/search-profile');
    await expect(page.getByRole('heading', { level: 1, name: en.searchProfile.title })).toBeVisible();
    await expectNoA11yViolations(page, 'search profile (phone)');

    await page.locator('input[type="file"]').setInputFiles(cvFile);
    const suggestions = page.getByTestId('cv-suggestions');
    await expect(suggestions.getByRole('checkbox', { name: 'backend engineer' })).toBeVisible();
    for (const skill of ['Go', 'PostgreSQL', 'Kubernetes']) {
      await expect(suggestions.getByRole('checkbox', { name: skill, exact: true })).toBeVisible();
    }
    await expectNoA11yViolations(page, 'search profile upload suggestions (phone)');
  });
});
