import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill } from '../support/messages';

const matched = ['Senior Go Engineer', 'Backend Developer (Go)'];

test.describe('job alerts', () => {
  test.beforeEach(async ({ request }) => {
    await expect
      .poll(
        async () => {
          const answer = await request.get('/api/v1/alerts/inbox');
          const body = (await answer.json()) as { items: { listing: { title: string } }[] };
          return body.items.map((i) => i.listing.title).sort();
        },
        { timeout: 30_000, message: 'the seeded matches reach the alerts inbox' },
      )
      .toEqual([...matched].sort());
  });

  test('displays matched listings, webhook configuration status, and isolation from Reminders inbox', async ({
    page,
    request,
  }) => {
    await page.goto('/alerts');
    await expect(page.getByRole('heading', { level: 1, name: en.alerts.title })).toBeVisible();
    await expect(page.getByTestId('webhook-state')).toHaveText(en.alerts.delivery.notConfigured);
    await expect(page.getByTestId('webhook-path')).toHaveText(en.alerts.delivery.setupPath);

    const rows = page.getByTestId('inbox-item');
    await expect(rows).toHaveCount(2);
    const backend = rows.filter({ hasText: 'Backend Developer (Go)' });
    await expect(backend.getByRole('link', { name: 'Backend Developer (Go)' })).toHaveAttribute(
      'href',
      '/discover?listing=019ac000-0000-7000-8000-000000000002',
    );
    await expect(rows.filter({ hasText: 'Senior Go Engineer' })).toContainText('Remote: Europe');
    await expect(page.getByRole('link', { name: en.alerts.filter.editKeywords })).toHaveAttribute('href', '/search-profile');
    await expect(page.getByTestId('area-row')).toHaveCount(3);
    await expectNoA11yViolations(page, 'alerts');

    // Alerts never pollute CVEnhanced's Reminders inbox.
    const remindersRes = await request.get('/api/v1/inbox');
    expect(remindersRes.status()).toBe(200);
    const remindersBody = (await remindersRes.json()) as { items: { type: string }[] };
    expect(remindersBody.items.some((item) => item.type.startsWith('alerts.'))).toBe(false);
  });

  test('tests webhook delivery, marks inbox read, and validates unknown geo city', async ({ page, isMobile }) => {
    test.skip(isMobile, 'shared alerts inbox state; verified once on desktop');
    await page.goto('/alerts');
    await page.getByRole('button', { name: en.alerts.delivery.sendTest }).click();
    await expect(page.getByTestId('test-result')).toHaveText(
      fill(en.alerts.delivery.testResult, { result: en.alerts.result.not_configured }),
    );

    await page.getByRole('button', { name: en.alerts.inbox.markAllRead }).click();
    await expect(page.getByTestId('unread-count')).toHaveCount(0);

    await page.getByRole('button', { name: en.alerts.filter.area.add }).click();
    const added = page.getByTestId('area-row').last();
    await added.getByLabel(en.alerts.filter.area.city).fill('Atlantis');
    await added.getByLabel(en.alerts.filter.area.country).fill('HU');
    await page.getByRole('button', { name: en.alerts.filter.save }).click();
    await expect(page.getByRole('alert')).toContainText(en.errors.status.ALERT_AREA_CITY_UNKNOWN);
    await expectNoA11yViolations(page, 'alerts validation error');
  });
});
