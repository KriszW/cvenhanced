import type { Page } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en } from '../support/messages';

/** The pages the menu and the footer lead to, as the shell renders them (the registry's order). */
async function shellPages(page: Page): Promise<string[]> {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  // On a phone the closed menu is off-screen and inert, so its links are read by id, not role.
  const hrefs = [
    ...(await page.locator('#app-navigation a[href]').evaluateAll((links) => links.map((a) => a.getAttribute('href') ?? ''))),
    ...(await page.getByRole('contentinfo').locator('a[href^="/"]').evaluateAll((links) => links.map((a) => a.getAttribute('href') ?? ''))),
  ];
  return [...new Set(hrefs.filter((href) => href.startsWith('/')))];
}

/** Resource errors the app expects: a 404 that means "none yet" (the latest CV analysis). */
const expectedResourceErrors = [/\/api\/v1\/cv\/suggestions\/latest$/];

// Every page of the menu and the footer, at this project's width (desktop 1280 px, phone 390 px)
// and in both colour schemes: it shows its heading, fits the width, logs no console error, throws
// nothing, and passes axe.
test.describe('every page', () => {
  for (const scheme of ['dark', 'light'] as const) {
    test(`every menu and footer page works in the ${scheme} scheme`, async ({ page }) => {
      const problems: string[] = [];
      page.on('pageerror', (error) => problems.push(`${page.url()}: page error: ${error.message}`));
      page.on('console', (message) => {
        if (message.type() !== 'error') return;
        const url = message.location().url;
        if (message.text().startsWith('Failed to load resource') && expectedResourceErrors.some((re) => re.test(url))) return;
        // Playwright injects its own script into every frame; the CV previews are sandboxed frames
        // without scripts, so Chrome reports that injection as blocked (it does so for a plain
        // sandboxed frame too). That is the sandbox working, not the app.
        if (message.text().startsWith("Blocked script execution in 'about:srcdoc'")) return;
        problems.push(`${page.url()}: console error: ${message.text()} (${url})`);
      });

      const pages = await shellPages(page);
      expect(pages).toEqual(expect.arrayContaining(['/', '/cv', '/jobs', '/tailoring', '/answers', '/inbox', '/settings', '/about']));
      // Each page is loaded, measured and checked by axe (about 2.5 s on this PC): the budget grows
      // with the registry instead of one fixed limit that a new page pushes over.
      test.setTimeout(20_000 + pages.length * 6_000);
      if (scheme === 'light') {
        await page.getByRole('button', { name: en.common.shell.toLight }).click();
      }
      await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', scheme);

      for (const path of pages) {
        await page.goto(path);
        await expect(page.getByRole('heading', { level: 1 }), path).toBeVisible();
        await page.waitForLoadState('networkidle');
        await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', scheme);
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        expect(overflow, `${path} is wider than the screen`).toBeLessThanOrEqual(0);
        await expectNoA11yViolations(page, `${path} (${scheme})`);
      }
      if (scheme === 'light') {
        await page.getByRole('button', { name: en.common.shell.toDark }).click();
        await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
      }
      expect(problems).toEqual([]);
    });
  }
});
