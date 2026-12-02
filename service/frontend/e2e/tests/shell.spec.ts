import type { Page } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill } from '../support/messages';

const mainNav = (page: Page) => page.getByRole('navigation', { name: en.common.shell.mainNavigation });

test.describe('app shell', () => {
  test('desktop: the menu, footer and pages come from the registry', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    await page.goto('/');
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByRole('button', { name: en.common.shell.openNavigation })).toBeHidden();
    for (const card of Object.values(en.home.cards)) {
      await expect(page.getByRole('heading', { level: 2, name: card.title })).toBeVisible();
    }
    // Every card links to its page; none is "coming soon" any more.
    const cards = page.getByRole('region', { name: en.home.cardsLabel });
    await expect(cards.getByRole('article')).toHaveCount(Object.keys(en.home.cards).length);
    await expect(cards.getByRole('link')).toHaveCount(Object.keys(en.home.cards).length);
    await expect(cards.getByText(en.common.status['coming-soon'])).toHaveCount(0);
    const hrefs = {
      mainCv: '/cv',
      importCv: '/cv-import',
      improveCv: '/cv-suggestions',
      discover: '/discover',
      searchProfile: '/search-profile',
      alerts: '/alerts',
      jobs: '/jobs',
      tailored: '/tailoring',
    } as const;
    for (const [key, href] of Object.entries(hrefs)) {
      const title = en.home.cards[key as keyof typeof hrefs].title;
      await expect(cards.getByRole('link', { name: fill(en.home.open, { name: title }) })).toHaveAttribute('href', href);
    }
    await expect(cards.getByRole('link', { name: en.home.pairExtension })).toHaveAttribute('href', '/settings');
    await expect(page).toHaveTitle(en.common.brand);
    await expectNoA11yViolations(page, 'home (desktop)');

    await mainNav(page).getByRole('link', { name: en.settings.nav.title }).click();
    await expect(page).toHaveURL(/\/settings$/);
    await expect(page.getByRole('heading', { level: 1, name: en.settings.title })).toBeVisible();
    await expect(page).toHaveTitle(fill(en.common.pageTitle, { page: en.settings.nav.title, brand: en.common.brand }));

    await page.getByRole('contentinfo').getByRole('link', { name: en.about.nav.title }).click();
    await expect(page.getByRole('heading', { level: 1, name: en.about.title })).toBeVisible();
    await expect(page.getByRole('row', { name: en.about.environment })).toContainText('local');
    await expect(page.getByRole('row', { name: new RegExp(`^${en.about.ai} `) })).toBeVisible();
    await expectNoA11yViolations(page, 'about (desktop)');

    await page.goto('/no-such-page');
    await expect(page.getByRole('heading', { level: 1, name: en.common.notFound.title })).toBeVisible();
    await expectNoA11yViolations(page, 'not found (desktop)');
  });

  test('desktop: the light theme passes the accessibility check too', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'desktop', 'desktop layout');
    await page.goto('/');
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
    await page.getByRole('button', { name: en.common.shell.toLight }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
    await expectNoA11yViolations(page, 'home (light)');
    await page.goto('/settings');
    await expect(page.getByRole('heading', { level: 1, name: en.settings.title })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
    await expectNoA11yViolations(page, 'settings (light)');
    await page.goto('/about');
    await expect(page.getByRole('heading', { level: 1, name: en.about.title })).toBeVisible();
    await expect(page.getByRole('row', { name: new RegExp(`^${en.about.ai} `) })).toBeVisible();
    await expectNoA11yViolations(page, 'about (light)');
    await page.getByRole('button', { name: en.common.shell.toDark }).click();
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  });

  test('phone: the menu opens from the header and closes after navigating', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'phone', 'phone layout');
    await page.goto('/');
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    // While closed the menu is off-screen and inert, so it is found by its id, not its role.
    const settingsLink = page.locator('#app-navigation a[href="/settings"]');
    await expect(settingsLink).not.toBeInViewport();
    await expectNoA11yViolations(page, 'home (phone)');

    await page.getByRole('button', { name: en.common.shell.openNavigation }).click();
    await expect(mainNav(page).getByRole('link', { name: en.settings.nav.title })).toBeInViewport();
    await expectNoA11yViolations(page, 'menu open (phone)');

    await mainNav(page).getByRole('link', { name: en.settings.nav.title }).click();
    await expect(page.getByRole('heading', { level: 1, name: en.settings.title })).toBeVisible();
    await expect(page.getByRole('button', { name: en.common.shell.openNavigation })).toBeVisible();
    await expect(settingsLink).not.toBeInViewport();
    await expectNoA11yViolations(page, 'settings (phone)');

    await page.getByRole('contentinfo').getByRole('link', { name: en.about.nav.title }).click();
    await expect(page.getByRole('heading', { level: 1, name: en.about.title })).toBeVisible();
    await expectNoA11yViolations(page, 'about (phone)');
  });
});
