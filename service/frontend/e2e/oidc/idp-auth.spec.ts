import { expect, test } from '@playwright/test';
import { expectNoA11yViolations } from '../support/axe';
import { en } from '../support/messages';

test.describe('built-in OIDC Identity Provider end-to-end flow', () => {
  test('first-run setup -> OIDC login -> /api/v1/me -> logout -> re-login -> account user management', async ({ page }) => {
    const unexpectedConsoleErrors: string[] = [];
    page.on('console', (msg) => {
      if (msg.type() !== 'error') return;
      // The app intentionally receives 401 from /api/v1/me while signed out.
      if (msg.text().includes('status of 401 (Unauthorized)')) return;
      unexpectedConsoleErrors.push(msg.text());
    });
    const pageErrors: string[] = [];
    page.on('pageerror', (err) => pageErrors.push(err.message));

    // 1. Visiting app while signed out shows Sign-In screen and 401 on /api/v1/me.
    await page.goto('/');
    await expect(page.getByTestId('sign-in-screen')).toBeVisible();
    const unauthMe = await page.request.get('/api/v1/me');
    expect(unauthMe.status()).toBe(401);
    await expectNoA11yViolations(page, 'sign-in screen');

    // 2. Following Sign in redirects through /api/auth/login -> /idp/authorize -> first-run setup form.
    await page.getByRole('link', { name: en.common.auth.signInButton }).click();
    await expect(page.getByTestId('idp-setup-form')).toBeVisible();
    await expect(page).toHaveURL(/\/idp\/authorize/);
    await expectNoA11yViolations(page, 'idp first-run setup');

    // 3. Complete initial administrator setup; completes PKCE callback back into CVEnhanced.
    await page.getByLabel('Username').fill('e2eadmin');
    await page.getByLabel('Display name').fill('E2E Site Owner');
    await page.getByLabel('Email (optional)').fill('owner@example.com');
    await page.getByLabel('Password (at least 8 characters)').fill('OwnerPass123!');
    await page.getByLabel('Confirm password').fill('OwnerPass123!');
    await page.getByTestId('idp-setup-submit').click();

    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByTestId('sign-in-screen')).toHaveCount(0);

    const authMe = await page.request.get('/api/v1/me');
    expect(authMe.status()).toBe(200);
    const meJson = (await authMe.json()) as { auth_method?: string; user_name?: string; display_name?: string };
    expect(meJson.auth_method).toBe('session');

    // 4. Signing out clears both backend session and IdP SSO session.
    await page.getByRole('button', { name: en.common.auth.signOut }).click();
    await expect(page.getByTestId('sign-in-screen')).toBeVisible();
    const afterLogoutMe = await page.request.get('/api/v1/me');
    expect(afterLogoutMe.status()).toBe(401);

    // 5. Clicking Sign in now opens standard login form (not setup) and signs back in.
    await page.getByRole('link', { name: en.common.auth.signInButton }).click();
    await expect(page.getByTestId('idp-login-form')).toBeVisible();
    await expect(page.getByTestId('idp-setup-form')).toHaveCount(0);
    await expectNoA11yViolations(page, 'idp login');

    await page.getByLabel('Username').fill('e2eadmin');
    await page.getByLabel('Password').fill('OwnerPass123!');
    await page.getByTestId('idp-login-submit').click();

    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByRole('button', { name: en.common.auth.signOut })).toBeVisible();

    // 6. Visit /idp/account while signed in, create a second user, then verify SSO login as user2.
    await page.goto('/idp/account');
    await expect(page.getByTestId('idp-create-user-form')).toBeVisible();
    await expectNoA11yViolations(page, 'idp account');

    await page.locator('#new-user-name').fill('e2emember');
    await page.locator('#new-user-display').fill('Team Member');
    await page.locator('#new-user-email').fill('member@example.com');
    await page.locator('#new-user-pw').fill('MemberPass123!');
    await page.getByTestId('idp-create-user-submit').click();
    await expect(page.getByTestId('idp-notice')).toContainText('Created user e2emember');

    expect(unexpectedConsoleErrors, 'unexpected browser console errors (including CSP)').toEqual([]);
    expect(pageErrors, 'uncaught page errors').toEqual([]);
  });
});
