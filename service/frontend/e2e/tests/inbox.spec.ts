import type { APIRequestContext } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en, fill, unique } from '../support/messages';

const inbox = en.inbox;
const reminders = en.settings.reminders;

const defaultSettings = { enabled: true, deadline_days_before: [3, 1, 0], follow_up_after_days: 7, time_zone: 'Europe/Budapest' };

/** Tomorrow's date (YYYY-MM-DD) in a time zone. */
function tomorrowIn(zone: string): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(
    new Date(Date.now() + 24 * 60 * 60 * 1000),
  );
}

async function unreadCount(request: APIRequestContext): Promise<number> {
  const response = await request.get('/api/v1/inbox/unread-count');
  expect(response.status()).toBe(200);
  return ((await response.json()) as { count: number }).count;
}

async function resetReminders(request: APIRequestContext): Promise<void> {
  expect((await request.put('/api/v1/jobs/reminder-settings', { data: defaultSettings })).status()).toBe(204);
}

test.describe('inbox and reminders', () => {
  test('a listing whose deadline is tomorrow is in the inbox and opens the listing', async ({ page, request }) => {
    await resetReminders(request);
    // The specs share one backend: start from an inbox with nothing unread.
    expect((await request.post('/api/v1/inbox/read-all')).status()).toBe(204);

    const title = unique('E2E Deadline Tomorrow');
    const saved = await request.post('/api/v1/jobs/listings/manual', {
      data: { title, company: 'Example Kft.', description_text: `${title}\nA fictional listing for the browser tests.` },
    });
    expect(saved.status()).toBe(201);
    const id = ((await saved.json()) as { listing: { id: string } }).listing.id;
    // A new deadline wakes the reminder job: the one-day reminder comes at once.
    const patched = await request.patch(`/api/v1/jobs/listings/${id}`, { data: { deadline: tomorrowIn('Europe/Budapest') } });
    expect(patched.status()).toBe(204);
    await expect.poll(() => unreadCount(request), { timeout: 15_000 }).toBe(1);

    await page.goto('/jobs');
    // The shell (and its bell) is there before the lazily loaded jobs page: axe checks the page
    // once it has its heading and the new listing, not the loading state between them.
    await expect(page.getByRole('heading', { level: 1, name: en.jobs.title })).toBeVisible();
    await expect(page.getByRole('list', { name: en.jobs.list.label }).getByRole('listitem').filter({ hasText: title })).toHaveCount(1);
    const bell = page.getByRole('banner').getByRole('link', { name: fill(inbox.bell.unread_one, { count: '1' }) });
    await expect(bell).toBeVisible();
    await expectNoA11yViolations(page, 'the bell with one unread notification');

    await bell.click();
    await expect(page.getByRole('heading', { level: 1, name: inbox.title })).toBeVisible();
    const list = page.getByRole('list', { name: inbox.list.label });
    const item = list.getByRole('listitem').filter({ hasText: title });
    await expect(item).toHaveCount(1);
    await expect(item).toContainText(inbox.list.unread);
    await expect(item).toContainText(fill(inbox.text.deadline.tomorrow, { listing: `${title} at Example Kft.`, date: '' }).split(',')[0] ?? '');
    await expectNoA11yViolations(page, 'inbox');

    await item.getByRole('link').click();
    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
    expect(new URL(page.url()).searchParams.get('listing')).toBe(id);
    await expect(page.getByRole('banner').getByRole('link', { name: inbox.bell.label, exact: true })).toBeVisible();
    await expect.poll(() => unreadCount(request)).toBe(0);
  });

  test('the reminder settings are saved', async ({ page, request }) => {
    await resetReminders(request);
    try {
      await page.goto('/settings');
      const card = page.getByRole('region', { name: reminders.title });
      await expect(card.getByRole('checkbox', { name: reminders.onTheDay })).toBeChecked();
      await expectNoA11yViolations(page, 'settings with the reminders card');

      await card.getByRole('checkbox', { name: reminders.onTheDay }).uncheck();
      await card.getByRole('checkbox', { name: fill(reminders.daysBefore_other, { count: '7' }) }).check();
      await card.getByLabel(reminders.followUpDays).fill('10');
      const zone = card.getByRole('combobox', { name: reminders.timeZone });
      await zone.click();
      await zone.fill('New_York');
      await page.getByRole('option', { name: 'America/New_York' }).click();
      await expectNoA11yViolations(page, 'the reminders card, changed');
      await card.getByRole('button', { name: reminders.save }).click();
      await expect(page.getByText(reminders.saved)).toBeVisible();

      await page.reload();
      const reloaded = page.getByRole('region', { name: reminders.title });
      await expect(reloaded.getByRole('checkbox', { name: fill(reminders.daysBefore_other, { count: '7' }) })).toBeChecked();
      await expect(reloaded.getByRole('checkbox', { name: reminders.onTheDay })).not.toBeChecked();
      await expect(reloaded.getByLabel(reminders.followUpDays)).toHaveValue('10');
      await expect(reloaded.getByRole('combobox', { name: reminders.timeZone })).toHaveValue('America/New_York');
      const stored = (await (await request.get('/api/v1/jobs/reminder-settings')).json()) as typeof defaultSettings;
      expect(stored).toEqual({ enabled: true, deadline_days_before: [7, 3, 1], follow_up_after_days: 10, time_zone: 'America/New_York' });
    } finally {
      await resetReminders(request);
    }
  });
});
