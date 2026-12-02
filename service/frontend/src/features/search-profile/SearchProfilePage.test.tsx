import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { apiError, json, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import type { CvSuggestions, SearchTerm } from './queries';
import SearchProfilePage from './SearchProfilePage';

const t = i18next.t.bind(i18next);

const cvSuggestions: CvSuggestions = {
  document_type: 'pdf',
  roles: [
    { term: 'backend engineer', count: 4, in_profile: false },
    { term: 'software engineer', count: 1, in_profile: false },
  ],
  skills: [
    { term: 'Go', count: 4, in_profile: true },
    { term: 'PostgreSQL', count: 3, in_profile: false },
    { term: 'Kubernetes', count: 3, in_profile: false },
  ],
};

const initialProfile: SearchTerm[] = [
  { term: 'golang', kind: 'skill' },
  { term: 'backend developer', kind: 'role' },
];

describe('SearchProfilePage', () => {
  it('shows terms, supports add/toggle/remove and saving', async () => {
    let stored = initialProfile;
    const puts: unknown[] = [];
    stubApi({
      'GET /api/v1/search-profile': () => json({ terms: stored }),
      'PUT /api/v1/search-profile': ({ body }) => {
        puts.push(body);
        stored = (body as { terms: SearchTerm[] }).terms;
        return json({ terms: stored });
      },
    });

    const user = userEvent.setup();
    renderPage(<SearchProfilePage />);

    const roles = await screen.findByTestId('terms-role');
    expect(within(roles).getByText('backend developer')).toBeInTheDocument();
    expect(within(screen.getByTestId('terms-skill')).getByText('golang')).toBeInTheDocument();

    await user.type(screen.getByLabelText(t('search-profile:add.label')), '  Platform   Engineer ');
    await user.click(screen.getByRole('button', { name: t('search-profile:add.submit') }));
    expect(within(screen.getByTestId('terms-role')).getByText('Platform Engineer')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: t('search-profile:terms.toRole', { term: 'golang' }) }));
    await user.click(screen.getByRole('button', { name: t('search-profile:terms.remove', { term: 'backend developer' }) }));
    await user.click(screen.getByRole('button', { name: t('search-profile:save.submit') }));

    expect(await screen.findByTestId('saved')).toHaveTextContent(t('search-profile:save.saved'));
    expect(puts).toEqual([
      {
        terms: [
          { term: 'golang', kind: 'role' },
          { term: 'Platform Engineer', kind: 'role' },
        ],
      },
    ]);
  });

  it('suggests roles and skills from Main CV on click and handles missing Main CV', async () => {
    let hasMainCv = false;
    stubApi({
      'GET /api/v1/search-profile': () => json({ terms: initialProfile }),
      'GET /api/v1/search-profile/main-cv-suggestions': () =>
        hasMainCv
          ? json({ ...cvSuggestions, document_type: 'main_cv' })
          : apiError('DISCOVER_MAIN_CV_MISSING', 8009, 422),
    });

    const user = userEvent.setup();
    renderPage(<SearchProfilePage />);

    await screen.findByTestId('terms-role');
    await user.click(screen.getByTestId('suggest-from-main-cv'));
    const missing = await screen.findByTestId('main-cv-missing');
    expect(within(missing).getByRole('link', { name: t('search-profile:cv.openMainCv') })).toHaveAttribute('href', '/cv');

    hasMainCv = true;
    await user.click(screen.getByTestId('suggest-from-main-cv'));
    const list = await screen.findByTestId('cv-suggestions');
    expect(within(list).getByRole('checkbox', { name: 'backend engineer' })).toBeChecked();
    expect(within(list).getByRole('checkbox', { name: 'Go' })).toBeDisabled();

    await user.click(screen.getByRole('button', { name: t('search-profile:cv.addSelected_other', { count: 4 }) }));
    expect(within(screen.getByTestId('terms-role')).getByText('backend engineer')).toBeInTheDocument();
    expect(within(screen.getByTestId('terms-skill')).getByText('PostgreSQL')).toBeInTheDocument();
  });

  it('refuses an oversized CV file locally without uploading', async () => {
    const calls = stubApi({
      'GET /api/v1/search-profile': () => json({ terms: initialProfile }),
    });
    const user = userEvent.setup();
    const { container } = renderPage(<SearchProfilePage />);
    await screen.findByTestId('terms-role');

    const big = new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'cv.pdf', { type: 'application/pdf' });
    const input = container.querySelector<HTMLInputElement>('input[type="file"]');
    if (input === null) throw new Error('missing file input');
    await user.upload(input, big);

    expect(await screen.findByRole('alert')).toHaveTextContent(t('search-profile:cv.tooLarge'));
    await waitFor(() => {
      expect(calls.filter((c) => c.method === 'POST')).toHaveLength(0);
    });
  });
});
