import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { json, noContent, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import { dayChoices, followUpDaysOf, timeZones } from './reminders';
import { RemindersSection } from './RemindersSection';

const t = i18next.t.bind(i18next);

const defaults = { enabled: true, deadline_days_before: [3, 1, 0], follow_up_after_days: 7, time_zone: 'Europe/Budapest' };

function stubSettings(initial: typeof defaults | (Omit<typeof defaults, 'follow_up_after_days'> & { follow_up_after_days: number | null })) {
  let settings = { ...initial };
  return stubApi({
    'GET /api/v1/jobs/reminder-settings': () => json(settings),
    'PUT /api/v1/jobs/reminder-settings': ({ body }) => {
      settings = body as typeof settings;
      return noContent();
    },
  });
}

const day = (count: number) => (count === 0 ? t('settings:reminders.onTheDay') : t('settings:reminders.daysBefore', { count }));

describe('RemindersSection', () => {
  it('saves the chosen days, follow-up and time zone', async () => {
    const calls = stubSettings(defaults);
    const user = userEvent.setup();
    renderPage(<RemindersSection />);

    expect(await screen.findByRole('checkbox', { name: day(3) })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: day(1) })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: day(0) })).toBeChecked();
    // Three are chosen: the others wait until one is taken off.
    expect(screen.getByRole('checkbox', { name: day(7) })).toBeDisabled();
    await user.click(screen.getByRole('checkbox', { name: day(0) }));
    await user.click(screen.getByRole('checkbox', { name: day(7) }));
    expect(screen.getByRole('checkbox', { name: day(7) })).toBeChecked();

    const after = screen.getByLabelText(t('settings:reminders.followUpDays'));
    await user.clear(after);
    await user.type(after, '10');

    const zone = screen.getByRole('combobox', { name: t('settings:reminders.timeZone') });
    await user.click(zone);
    await user.clear(zone);
    await user.paste('New_York');
    await user.click(await screen.findByRole('option', { name: 'America/New_York' }));

    await user.click(screen.getByRole('button', { name: t('settings:reminders.save') }));
    expect(await screen.findByText(t('settings:reminders.saved'))).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
      enabled: true,
      deadline_days_before: [7, 3, 1],
      follow_up_after_days: 10,
      time_zone: 'America/New_York',
    });
  });

  it('refuses a follow-up outside 1 to 60 days without calling the API', async () => {
    const calls = stubSettings(defaults);
    const user = userEvent.setup();
    renderPage(<RemindersSection />);
    const after = await screen.findByLabelText(t('settings:reminders.followUpDays'));
    await user.clear(after);
    await user.click(screen.getByRole('button', { name: t('settings:reminders.save') }));
    expect(await screen.findByText(t('settings:reminders.followUpRange', { min: 1, max: 60 }))).toBeInTheDocument();
    expect(calls.some((c) => c.method === 'PUT')).toBe(false);
  });

  it('switches reminders off, and the follow-up off', async () => {
    const calls = stubSettings(defaults);
    const user = userEvent.setup();
    renderPage(<RemindersSection />);
    await user.click(await screen.findByRole('checkbox', { name: t('settings:reminders.followUp') }));
    expect(screen.getByLabelText(t('settings:reminders.followUpDays'))).toBeDisabled();
    await user.click(screen.getByRole('switch', { name: (name) => name.startsWith(t('settings:reminders.enabled')) }));
    expect(screen.getByRole('checkbox', { name: day(3) })).toBeDisabled();
    await user.click(screen.getByRole('button', { name: t('settings:reminders.save') }));
    await waitFor(() => {
      expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
        enabled: false,
        deadline_days_before: [3, 1, 0],
        follow_up_after_days: null,
        time_zone: 'Europe/Budapest',
      });
    });
  });

  it('offers the browser’s time zone and a saved day that is not one of the usual choices', async () => {
    const zone = vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue({
      ...new Intl.DateTimeFormat('en').resolvedOptions(),
      timeZone: 'Asia/Tokyo',
    });
    try {
      const calls = stubSettings({ ...defaults, deadline_days_before: [10], follow_up_after_days: null });
      const user = userEvent.setup();
      renderPage(<RemindersSection />);
      expect(await screen.findByRole('checkbox', { name: day(10) })).toBeChecked();
      expect(screen.getByLabelText(t('settings:reminders.followUpDays'))).toBeDisabled();
      await user.click(screen.getByRole('button', { name: t('settings:reminders.useBrowserZone', { zone: 'Asia/Tokyo' }) }));
      await user.click(screen.getByRole('button', { name: t('settings:reminders.save') }));
      await waitFor(() => {
        expect((calls.find((c) => c.method === 'PUT')?.body as { time_zone: string } | undefined)?.time_zone).toBe('Asia/Tokyo');
      });
    } finally {
      zone.mockRestore();
    }
  });
});

describe('reminder choices', () => {
  it('lists every zone the browser knows, with UTC and the saved one', () => {
    const zones = timeZones('Etc/GMT+5');
    expect(zones).toContain('Europe/Budapest');
    expect(zones).toContain('UTC');
    expect(zones).toContain('Etc/GMT+5');
    expect(new Set(zones).size).toBe(zones.length);
  });

  it('offers the usual days and the saved ones', () => {
    expect(dayChoices([10, 1])).toEqual([0, 1, 2, 3, 5, 7, 10, 14]);
  });

  it('reads the follow-up days', () => {
    expect([7, '12', ' 60 ', 0, 61, '', '1.5', 'x'].map(followUpDaysOf)).toEqual([7, 12, 60, null, null, null, null, null]);
  });
});
