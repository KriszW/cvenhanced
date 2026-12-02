import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { json, noContent, owner, stubApi, token, apiError } from '@/test/api';
import { renderPage } from '@/test/render';
import SettingsPage from './SettingsPage';

const t = i18next.t.bind(i18next);

function stubOwner(initial = owner) {
  let me = { ...initial };
  return {
    'GET /api/v1/me': () => json(me),
    'PATCH /api/v1/me': ({ body }: { body: unknown }) => {
      me = { ...me, ...(body as object) };
      return noContent();
    },
  };
}

describe('SettingsPage', () => {
  it('shows a new token once, copies it, and drops it when the dialog closes', async () => {
    const secret = `cve_${'Q'.repeat(43)}`;
    let items: ReturnType<typeof token>[] = [];
    const calls = stubApi({
      ...stubOwner(),
      'GET /api/v1/tokens': () => json({ items, next_cursor: null }),
      'POST /api/v1/tokens': () => {
        items = [token(1, { name: 'Laptop', display_prefix: 'QQQQQQQQ' })];
        return json({ ...items[0], token: secret }, 201);
      },
    });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);

    await screen.findByText(t('settings:tokens.empty'));
    await user.type(screen.getByLabelText(t('settings:tokens.name'), { exact: false }), '  Laptop ');
    await user.click(screen.getByRole('button', { name: t('settings:tokens.create') }));

    const dialog = await screen.findByRole('dialog', { name: t('settings:tokens.createdTitle') });
    expect(within(dialog).getByDisplayValue(secret)).toBeInTheDocument();
    expect(within(dialog).getByText(t('settings:tokens.createdWarning'))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: t('settings:tokens.copyToken') }));
    await expect(navigator.clipboard.readText()).resolves.toBe(secret);

    await user.click(within(dialog).getByRole('button', { name: t('settings:tokens.done') }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(document.body.innerHTML).not.toContain(secret);
    expect(await screen.findByText('Laptop')).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ name: 'Laptop' });
  });

  it('refuses an empty token name without calling the API', async () => {
    const calls = stubApi({ ...stubOwner(), 'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }) });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);
    await screen.findByText(t('settings:tokens.empty'));
    await user.type(screen.getByLabelText(t('settings:tokens.name'), { exact: false }), '   ');
    await user.click(screen.getByRole('button', { name: t('settings:tokens.create') }));
    expect(await screen.findByText(t('settings:tokens.nameRequired'))).toBeInTheDocument();
    expect(calls.some((c) => c.method === 'POST')).toBe(false);
  });

  it('revokes a token only after confirmation', async () => {
    const old = token(1, { name: 'Old laptop' });
    let revoked = false;
    const calls = stubApi({
      ...stubOwner(),
      'GET /api/v1/tokens': () =>
        json({ items: [revoked ? { ...old, revoked_at: '2026-11-28T10:00:00Z' } : old], next_cursor: null }),
      'DELETE /api/v1/tokens/:id': () => {
        revoked = true;
        return noContent();
      },
    });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);
    const revokeName = t('settings:tokens.revokeLabel', { name: 'Old laptop' });

    await user.click(await screen.findByRole('button', { name: revokeName }));
    let dialog = await screen.findByRole('dialog', { name: t('settings:tokens.revokeTitle') });
    await user.click(within(dialog).getByRole('button', { name: t('actions.cancel') }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);

    await user.click(screen.getByRole('button', { name: revokeName }));
    dialog = await screen.findByRole('dialog', { name: t('settings:tokens.revokeTitle') });
    await user.click(within(dialog).getByRole('button', { name: t('settings:tokens.revokeConfirm') }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: revokeName })).not.toBeInTheDocument();
    });
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual([`/api/v1/tokens/${old.id}`]);
    expect(screen.getByText(/^Revoked /)).toBeInTheDocument();
  });

  it('shows the error from the catalogue when revoking fails', async () => {
    const old = token(1, { name: 'Old laptop' });
    stubApi({
      ...stubOwner(),
      'GET /api/v1/tokens': () => json({ items: [old], next_cursor: null }),
      'DELETE /api/v1/tokens/:id': () => apiError('TOKEN_NOT_FOUND', 2003, 404, 'trace-revoke-1'),
    });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);
    await user.click(await screen.findByRole('button', { name: t('settings:tokens.revokeLabel', { name: 'Old laptop' }) }));
    const dialog = await screen.findByRole('dialog', { name: t('settings:tokens.revokeTitle') });
    await user.click(within(dialog).getByRole('button', { name: t('settings:tokens.revokeConfirm') }));
    expect(await within(dialog).findByText(t('errors:status.TOKEN_NOT_FOUND'))).toBeInTheDocument();
    expect(within(dialog).getByText('trace-revoke-1')).toBeInTheDocument();
  });

  it('loads the next page of tokens with the cursor and keeps the first page', async () => {
    const calls = stubApi({
      ...stubOwner(),
      'GET /api/v1/tokens': ({ query }) =>
        query.get('before') === 'cursor-1'
          ? json({ items: [token(2)], next_cursor: null })
          : json({ items: [token(1)], next_cursor: 'cursor-1' }),
    });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);
    await screen.findByText('Token 1');
    await user.click(screen.getByRole('button', { name: t('actions.loadMore') }));
    expect(await screen.findByText('Token 2')).toBeInTheDocument();
    expect(screen.getByText('Token 1')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('actions.loadMore') })).not.toBeInTheDocument();
    expect(calls.filter((c) => c.path === '/api/v1/tokens').map((c) => c.query.get('before'))).toEqual([null, 'cursor-1']);
  });

  it('saves the profile and switches the interface language at once', async () => {
    const calls = stubApi({ ...stubOwner(), 'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }) });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);

    const name = await screen.findByLabelText(t('settings:profile.displayName'), { exact: false });
    expect(name).toHaveValue('Alex Example');
    await user.clear(name);
    await user.type(name, 'Kim Example');
    await user.click(screen.getByRole('radio', { name: 'Magyar' }));
    await user.click(screen.getByRole('button', { name: t('settings:profile.save') }));

    expect(
      await screen.findByRole('heading', { level: 1, name: t('settings:title', { lng: 'hu' }) }),
    ).toBeInTheDocument();
    expect(i18next.language).toBe('hu');
    expect(document.documentElement.lang).toBe('hu');
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ display_name: 'Kim Example', locale: 'hu' });
  });

  it('offers the browser’s language to an owner who never chose one, and keeps a chosen one', async () => {
    const languages = vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['hu-HU', 'en']);
    try {
      stubApi({
        ...stubOwner({ ...owner, locale: 'en', locale_saved: false }),
        'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }),
      });
      const view = renderPage(<SettingsPage />);
      expect(await screen.findByRole('radio', { name: 'Magyar' })).toBeChecked();
      view.unmount();

      stubApi({ ...stubOwner({ ...owner, locale: 'en', locale_saved: true }), 'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }) });
      renderPage(<SettingsPage />);
      expect(await screen.findByRole('radio', { name: 'English' })).toBeChecked();
    } finally {
      languages.mockRestore();
    }
  });

  it('shows the server address the extension should use', async () => {
    stubApi({ ...stubOwner(), 'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }) });
    renderPage(<SettingsPage />);
    expect(await screen.findByDisplayValue(window.location.origin)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('settings:extension.copyAddress') })).toBeInTheDocument();
  });

  it('links to job discovery, search profile, sources, and alerts, and switches to German', async () => {
    const calls = stubApi({ ...stubOwner(), 'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }) });
    const user = userEvent.setup();
    renderPage(<SettingsPage />);

    const discovery = await screen.findByRole('region', { name: t('settings:discovery.title') });
    expect(within(discovery).getByRole('link', { name: t('settings:discovery.discover') })).toHaveAttribute('href', '/discover');
    expect(within(discovery).getByRole('link', { name: t('settings:discovery.searchProfile') })).toHaveAttribute(
      'href',
      '/search-profile',
    );
    expect(within(discovery).getByRole('link', { name: t('settings:discovery.sources') })).toHaveAttribute('href', '/sources');
    expect(within(discovery).getByRole('link', { name: t('settings:discovery.alerts') })).toHaveAttribute('href', '/alerts');

    await user.click(await screen.findByRole('radio', { name: t('settings:profile.languages.de') }));
    await user.click(screen.getByRole('button', { name: t('settings:profile.save') }));
    expect(await screen.findByRole('heading', { level: 1, name: t('settings:title', { lng: 'de' }) })).toBeInTheDocument();
    expect(i18next.language).toBe('de');
    expect(calls.find((c) => c.method === 'PATCH')?.body).toMatchObject({ locale: 'de' });
  });
});
