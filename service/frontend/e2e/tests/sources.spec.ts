import type { Locator } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill } from '../support/messages';

async function flip(toggle: Locator) {
  await toggle.evaluate((el) => {
    el.scrollIntoView({ block: 'center' });
  });
  await toggle.click({ force: true });
}

test.describe('sources', () => {
  test('shows every registered source, attribution, and run history', async ({ page }) => {
    await page.goto('/sources');
    await expect(page.getByRole('heading', { level: 1, name: en.sources.title })).toBeVisible();
    await expect(page).toHaveTitle(fill(en.common.pageTitle, { page: en.sources.nav.title, brand: en.common.brand }));

    for (const [key, name] of [
      ['remoteok', 'Remote OK'],
      ['remotive', 'Remotive'],
      ['arbeitnow', 'Arbeitnow'],
    ] as const) {
      const card = page.getByTestId(`source-card-${key}`);
      await expect(card.getByRole('heading', { name })).toBeVisible();
      await expect(card.getByTestId('attribution')).toContainText(name);
    }
    await expectNoA11yViolations(page, 'sources');

    await page.getByRole('button', { name: fill(en.sources.history.openLabel, { name: 'Remote OK' }) }).click();
    const dialog = page.getByRole('dialog', { name: fill(en.sources.history.title, { name: 'Remote OK' }) });
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText(en.sources.history.empty);
    await expectNoA11yViolations(page, 'source run history');
    await dialog.getByRole('button', { name: en.sources.history.close }).click();
    await expect(dialog).toBeHidden();
  });

  test('toggles a source off/on and requests a run', async ({ page, request, isMobile }) => {
    const [key, name] = isMobile ? (['remotive', 'Remotive'] as const) : (['arbeitnow', 'Arbeitnow'] as const);
    expect((await request.patch(`/api/v1/sources/${key}`, { data: { enabled: true } })).status()).toBe(204);
    await page.goto('/sources');
    const card = page.getByTestId(`source-card-${key}`);
    const toggle = card.getByRole('switch', { name: fill(en.sources.card.enabledLabel, { name }) });
    const runNow = card.getByRole('button', { name: fill(en.sources.run.nowLabel, { name }) });
    await expect(toggle).toBeChecked();

    await flip(toggle);
    await expect(toggle).not.toBeChecked();
    await expect(runNow).toBeDisabled();
    await page.reload();
    await expect(toggle).not.toBeChecked();
    await expectNoA11yViolations(page, 'sources disabled');

    await flip(toggle);
    await expect(toggle).toBeChecked();
    if ((await card.getByTestId('run-requested').count()) === 0) {
      await runNow.click();
    }
    await expect(card.getByTestId('run-requested')).toHaveText(en.sources.run.requested);
    await expect(runNow).toBeDisabled();
  });
});
