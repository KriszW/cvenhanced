import { expect, expectAccessible, FIXTURES, openPanel, tabIdOf, test } from './fixtures';

// The extension's pages follow the browser's colour scheme (D-30), unless the owner picks one in
// the options; axe passes in both (the panel's other states are checked in both schemes by every
// spec through expectAccessible). Needs no backend.

test('the pages follow the browser\'s scheme, or the one chosen in the options', async ({ context, worker, extensionId }) => {
  const url = `${FIXTURES}/careers/jsonld-only.html`;
  const page = await context.newPage();
  await page.goto(url);
  const tabId = await tabIdOf(worker, url);
  const panel = await openPanel(context, extensionId, tabId);
  await expect(panel.getByTestId('listing-title')).toHaveText('QA Engineer');

  // System (the default): the browser's scheme, also when it changes.
  await panel.emulateMedia({ colorScheme: 'dark' });
  await expect(panel.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  await panel.emulateMedia({ colorScheme: 'light' });
  await expect(panel.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');

  const options = await context.newPage();
  await options.goto(`chrome-extension://${extensionId}/options.html`);
  await expect(options.getByRole('heading', { name: 'Appearance' })).toBeVisible();
  await expectAccessible(options, 'options page');

  // Light, chosen while the browser is dark: both pages turn light at once.
  await options.emulateMedia({ colorScheme: 'dark' });
  await panel.emulateMedia({ colorScheme: 'dark' });
  await options.getByLabel('Colour scheme').first().click();
  await options.getByRole('option', { name: 'Light' }).click();
  await expect(options.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
  await expect(panel.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');

  // Dark, chosen while the browser is light; and it stays after a reload.
  await options.emulateMedia({ colorScheme: 'light' });
  await options.getByLabel('Colour scheme').first().click();
  await options.getByRole('option', { name: 'Dark' }).click();
  await expect(options.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  await options.reload();
  await expect(options.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');

  // Back to System.
  await options.getByLabel('Colour scheme').first().click();
  await options.getByRole('option', { name: 'System (follow the browser)' }).click();
  await expect(options.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
});
