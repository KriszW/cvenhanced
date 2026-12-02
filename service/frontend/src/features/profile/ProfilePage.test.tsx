import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Schemas } from '@/shared/api/client';
import { i18next } from '@/shared/i18n';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import ProfilePage from './ProfilePage';

const t = i18next.t.bind(i18next);

function view(
  overrides: Partial<Schemas['ApplicationProfile']> = {},
  isDefault = true,
): Schemas['ApplicationProfileView'] {
  return {
    is_default: isDefault,
    updated_at: isDefault ? null : '2026-11-28T09:00:00Z',
    profile: {
      contact: {
        given_name: 'Jordan',
        family_name: 'Sample',
        email: 'jordan@example.com',
        phone: '',
        address: { city: 'Budapest' },
      },
      links: { other: [] },
      work_authorisation: { authorised_regions: [], needs_sponsorship: false, visa_status: '' },
      notice_period_text: '',
      relocation: { willing: false, regions: [] },
      remote_preference: 'any',
      driving_licence: { has: false, categories: [] },
      references: [],
      ...overrides,
    },
  };
}

describe('ProfilePage', () => {
  it('starts from the default and saves the salary as integer minor units', async () => {
    const calls = stubApi({ 'GET /api/v1/profile': () => json(view()), 'PUT /api/v1/profile': () => noContent() });
    const user = userEvent.setup();
    renderPage(<ProfilePage />);
    expect(await screen.findByText(t('profile:default'))).toBeInTheDocument();
    expect(screen.getByLabelText(t('profile:fields.givenName'))).toHaveValue('Jordan');

    fireEvent.change(screen.getByLabelText(t('profile:fields.amount')), { target: { value: '1,999.99' } });
    fireEvent.change(screen.getByLabelText(t('profile:fields.noticeDays')), { target: { value: '30' } });
    await user.click(screen.getByRole('radio', { name: t('profile:remote.hybrid') }));
    await user.click(screen.getByRole('button', { name: t('profile:fields.addReference') }));
    fireEvent.change(screen.getByLabelText(new RegExp(`^${t('profile:fields.referenceName')}`)), {
      target: { value: ' Sam Referee ' },
    });
    await user.click(screen.getByRole('button', { name: t('profile:save') }));

    await waitFor(() => {
      expect(calls.some((c) => c.method === 'PUT')).toBe(true);
    });
    const body = calls.find((c) => c.method === 'PUT')?.body as Schemas['ApplicationProfile'];
    expect(body.salary).toEqual({
      amount: { amount_minor: 199999, currency: 'EUR' },
      period: 'year',
      negotiable: false,
    });
    expect(Number.isInteger(body.salary?.amount.amount_minor)).toBe(true);
    expect(body.notice_period_days).toBe(30);
    expect(body.remote_preference).toBe('hybrid');
    expect(body.references).toEqual([{ name: 'Sam Referee', relation: '', contact: '' }]);
    expect(body.contact.address).toEqual({ city: 'Budapest' });
    expect(body.links).toEqual({ other: [] });
  });

  it('shows a saved profile and refuses an incomplete reference and a bad link before sending', async () => {
    const calls = stubApi({
      'GET /api/v1/profile': () =>
        json(
          view(
            { salary: { amount: { amount_minor: 2_400_000_000, currency: 'HUF' }, period: 'year', negotiable: true } },
            false,
          ),
        ),
    });
    const user = userEvent.setup();
    renderPage(<ProfilePage />);
    expect(await screen.findByLabelText(t('profile:fields.amount'))).toHaveValue('24,000,000');
    expect(screen.queryByText(t('profile:default'))).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(t('profile:fields.github')), { target: { value: 'github' } });
    await user.click(screen.getByRole('button', { name: t('profile:fields.addReference') }));
    await user.click(screen.getByRole('button', { name: t('profile:save') }));
    expect(await screen.findByText(t('profile:problems.url'))).toBeInTheDocument();
    expect(screen.getByText(t('profile:problems.required'))).toBeInTheDocument();
    expect(calls.some((c) => c.method === 'PUT')).toBe(false);
  });

  it('shows the error of a refused save', async () => {
    stubApi({
      'GET /api/v1/profile': () => json(view()),
      'PUT /api/v1/profile': () => apiError('VALIDATION_FAILED', 1001, 400),
    });
    const user = userEvent.setup();
    renderPage(<ProfilePage />);
    await user.click(await screen.findByRole('button', { name: t('profile:save') }));
    expect(await screen.findByText(t('errors:status.VALIDATION_FAILED'))).toBeInTheDocument();
  });
});
