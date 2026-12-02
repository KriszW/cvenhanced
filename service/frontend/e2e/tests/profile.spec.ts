import { expect, test } from '../support/fixtures';
import { expectNoA11yViolations } from '../support/axe';
import { en } from '../support/messages';

test.describe('application profile', () => {
  test('save the salary and the notice period; money travels as integer minor units', async ({ page }) => {
    await page.goto('/profile');
    await expect(page.getByRole('heading', { level: 1, name: en.profile.title })).toBeVisible();
    await expectNoA11yViolations(page, `profile (${test.info().project.name})`);

    const days = String(10 + Math.floor(Math.random() * 80));
    await page.getByLabel(en.profile.fields.amount).fill('1999.99');
    await page.getByLabel(en.profile.fields.noticeDays).fill(days);
    // The segmented control's radios are visually hidden behind their labels.
    await page.getByText(en.profile.remote.hybrid, { exact: true }).click();
    await page.getByRole('button', { name: en.profile.save }).click();
    await expect(page.getByText(en.profile.saved)).toBeVisible();

    const answer = await page.request.get('/api/v1/profile');
    const body = (await answer.json()) as {
      is_default: boolean;
      profile: {
        salary?: { amount: { amount_minor: number; currency: string } };
        notice_period_days?: number;
        remote_preference: string;
      };
    };
    expect(body.is_default).toBe(false);
    expect(body.profile.salary?.amount.amount_minor).toBe(199999);
    expect(Number.isInteger(body.profile.salary?.amount.amount_minor)).toBe(true);
    expect(body.profile.notice_period_days).toBe(Number(days));
    expect(body.profile.remote_preference).toBe('hybrid');

    await page.reload();
    await expect(page.getByLabel(en.profile.fields.noticeDays)).toHaveValue(days);
    await expect(page.getByLabel(en.profile.fields.amount)).toHaveValue('1,999.99');
  });
});
