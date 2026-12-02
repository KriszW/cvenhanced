import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill } from '../support/messages';

const BACKEND_DEVELOPER = '019ac000-0000-7000-8000-000000000002';

test.describe('discover jobs', () => {
  test('lists seeded jobs with facts and filters by technology and spoken languages', async ({ page, isMobile }) => {
    await page.goto('/discover');
    await expect(page.getByRole('heading', { level: 1, name: en.discover.title })).toBeVisible();
    const list = page.getByRole('list', { name: en.discover.listLabel });
    await expect(list.getByRole('listitem')).toHaveCount(6);

    const row = list.getByRole('listitem', { name: 'Senior Go Engineer at Seed Acme' });
    await expect(row).toContainText('Remote from Europe');
    await expect(row).toContainText('Kubernetes');
    await expect(row.getByTestId('salary')).toContainText('€60,000');
    await expect(row).toContainText('Remote OK');
    await expect(row).toContainText('Remotive');
    await expectNoA11yViolations(page, 'discover list');

    if (isMobile) await page.getByRole('button', { name: en.discover.filter.show }).click();
    await page.getByRole('combobox', { name: en.discover.filter.tech }).click();
    await page.getByRole('option', { name: 'Kubernetes (2)' }).click();
    await page.keyboard.press('Escape');

    await expect(page).toHaveURL(/[?&]tech=Kubernetes(&|$)/);
    await expect(list.getByRole('listitem')).toHaveCount(2);
    await expect(list.getByRole('link', { name: 'Senior Go Engineer' })).toBeVisible();
    await expect(list.getByRole('link', { name: 'DevOps Engineer' })).toBeVisible();

    await page.goto('/discover?lang=en&lang=hu');
    await expect(list.getByRole('listitem')).toHaveCount(4);
    await expect(list.getByRole('link', { name: 'Java Entwickler' })).toHaveCount(0);
    await expect(list.getByRole('link', { name: 'DevOps Engineer' })).toHaveCount(0);
  });

  test('opens listing drawer, shows attribution, and tracks into Jobs for tailoring', async ({ page, isMobile }) => {
    await page.goto('/discover');
    await page.getByRole('link', { name: 'Backend Developer (Go)' }).click();
    await expect(page).toHaveURL(new RegExp(`[?&]listing=${BACKEND_DEVELOPER}`));

    const dialog = page.getByRole('dialog', { name: 'Backend Developer (Go)' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId('description')).toHaveText('Hybrid work in Budapest: Go, Docker and AWS.');
    await expect(dialog).toContainText('Seed Beta');
    await expect(dialog).toContainText('Budapest, Hungary');
    const sourceLink = dialog.getByRole('link', { name: fill(en.discover.detail.openOn, { name: 'Arbeitnow' }) });
    await expect(sourceLink).toHaveAttribute('href', 'https://www.arbeitnow.com/jobs/seed-2');
    await expect(sourceLink).toHaveAttribute('target', '_blank');
    if (isMobile) {
      const box = await dialog.boundingBox();
      expect(box?.width).toBeGreaterThanOrEqual(389);
    }
    await expectNoA11yViolations(page, 'discover drawer');

    await dialog.getByTestId('track-listing-drawer').click();
    await expect(page).toHaveURL(/\/jobs\?listing=.*#tailor-cv$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Backend Developer (Go)' })).toBeVisible();
    await expect(page.getByText(en.jobs.detail.detection.discover)).toBeVisible();
    await expect(page.getByRole('region', { name: en.jobs.slot.tailorTitle })).toBeVisible();
    await expectNoA11yViolations(page, 'tracked discovered job');
  });
});
