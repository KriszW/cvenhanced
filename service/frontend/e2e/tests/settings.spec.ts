import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { de, en, fill, hu, unique } from '../support/messages';

test.describe('settings', () => {
  test('pairing: create a token, copy it once, use it, revoke it', async ({ page, context, baseURL }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: new URL(baseURL ?? '').origin });
    await page.goto('/settings');
    await expect(page.getByRole('heading', { level: 1, name: en.settings.title })).toBeVisible();
    await expect(page.getByLabel(en.settings.extension.address)).toHaveValue(new URL(page.url()).origin);
    await expectNoA11yViolations(page, 'settings');

    const name = unique('E2E token');
    await page.getByLabel(en.settings.tokens.name).fill(name);
    await page.getByRole('button', { name: en.settings.tokens.create }).click();

    const dialog = page.getByRole('dialog', { name: en.settings.tokens.createdTitle });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText(en.settings.tokens.createdWarning)).toBeVisible();
    const secret = await dialog.getByLabel(fill(en.settings.tokens.createdTokenLabel, { name })).inputValue();
    expect(secret).toMatch(/^cve_[A-Za-z0-9_-]{43}$/);
    await expectNoA11yViolations(page, 'new token dialog');

    await dialog.getByRole('button', { name: en.settings.tokens.copyToken }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(secret);

    // The extension's view: the token acts as the owner.
    const me = await page.request.get('/api/v1/me', { headers: { Authorization: `Bearer ${secret}` } });
    expect(me.status()).toBe(200);
    expect(((await me.json()) as { auth_method: string }).auth_method).toBe('token');

    await dialog.getByRole('button', { name: en.settings.tokens.done }).click();
    await expect(dialog).toBeHidden();
    expect(await page.content()).not.toContain(secret);

    const row = page.getByRole('listitem', { name });
    await expect(row).toContainText(en.settings.tokens.active);
    await page.reload();
    await expect(row).toContainText(en.settings.tokens.active);
    expect(await page.content()).not.toContain(secret);

    await row.getByRole('button', { name: fill(en.settings.tokens.revokeLabel, { name }) }).click();
    const confirm = page.getByRole('dialog', { name: en.settings.tokens.revokeTitle });
    await expect(confirm).toContainText(name);
    await expectNoA11yViolations(page, 'revoke dialog');
    await confirm.getByRole('button', { name: en.settings.tokens.revokeConfirm }).click();
    await expect(confirm).toBeHidden();
    await expect(row).toContainText(fill(en.settings.tokens.revoked, { date: '' }).trim());
    await expect(row.getByRole('button')).toHaveCount(0);

    const refused = await page.request.get('/api/v1/me', { headers: { Authorization: `Bearer ${secret}` } });
    expect(refused.status()).toBe(401);
    expect(((await refused.json()) as { status_name: string }).status_name).toBe('ACCESS_TOKEN_INVALID');
  });

  test('profile: the name and the interface language are saved and applied at once', async ({ page }) => {
    await page.goto('/settings');
    await expect(page.getByRole('heading', { level: 1, name: en.settings.title })).toBeVisible();

    const name = unique('Alex');
    await page.getByLabel(en.settings.profile.displayName).fill(name);
    await page.getByRole('radio', { name: en.settings.profile.languages.hu }).check();
    await page.getByRole('button', { name: en.settings.profile.save }).click();
    await expect(page.getByRole('heading', { level: 1, name: hu.settings.title })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', 'hu');
    await expectNoA11yViolations(page, 'settings in Hungarian');

    await page.reload();
    await expect(page.getByRole('heading', { level: 1, name: hu.settings.title })).toBeVisible();
    await expect(page.getByLabel(hu.settings.profile.displayName)).toHaveValue(name);

    await page.getByRole('radio', { name: hu.settings.profile.languages.de }).check();
    await page.getByRole('button', { name: hu.settings.profile.save }).click();
    await expect(page.getByRole('heading', { level: 1, name: de.settings.title })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', 'de');
    const discovery = page.getByRole('region', { name: de.settings.discovery.title });
    await expect(page.getByRole('heading', { level: 2, name: de.settings.discovery.title })).toBeVisible();
    await expect(discovery.getByRole('link', { name: de.settings.discovery.discover })).toHaveAttribute('href', '/discover');
    await expect(discovery.getByRole('link', { name: de.settings.discovery.searchProfile })).toHaveAttribute('href', '/search-profile');
    await expect(discovery.getByRole('link', { name: de.settings.discovery.sources })).toHaveAttribute('href', '/sources');
    await expect(discovery.getByRole('link', { name: de.settings.discovery.alerts })).toHaveAttribute('href', '/alerts');
    await expectNoA11yViolations(page, 'settings in German');

    await page.reload();
    await expect(page.getByRole('heading', { level: 1, name: de.settings.title })).toBeVisible();
    await expect(page.getByLabel(de.settings.profile.displayName)).toHaveValue(name);

    await page.getByRole('radio', { name: de.settings.profile.languages.en }).check();
    await page.getByRole('button', { name: de.settings.profile.save }).click();
    await expect(page.getByRole('heading', { level: 1, name: en.settings.title })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  });
});
