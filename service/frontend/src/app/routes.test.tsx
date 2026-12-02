import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { apiError, json, owner, stubApi } from '@/test/api';
import { renderRoutes } from '@/test/render';
import { features } from './registry';
import { buildRoutes } from './routes';

const t = i18next.t.bind(i18next);

function stubBackend() {
  return stubApi({
    'GET /api/v1/me': () => json(owner),
    'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }),
    'GET /api/v1/info': () =>
      json({
        name: 'cvenhanced',
        version: '0.1.0',
        commit: 'abc1234',
        env: 'test',
        login_enabled: false,
        owner_mode: true,
        ai_configured: false,
        ai_provider: null,
      }),
  });
}

describe('registry', () => {
  it('has unique ids and paths, and each feature’s namespace has its title', () => {
    expect(new Set(features.map((f) => f.id)).size).toBe(features.length);
    expect(new Set(features.map((f) => f.path)).size).toBe(features.length);
    for (const feature of features) {
      expect(t(`${feature.id}:${feature.titleKey}` as 'brand')).not.toBe(feature.titleKey);
    }
  });
});

describe('routes from the registry', () => {
  it('give every feature one route inside the shell, plus a catch-all', () => {
    const [shell] = buildRoutes();
    const children = shell?.children ?? [];
    expect(shell?.path).toBe('/');
    expect(children).toHaveLength(features.length + 1);
    for (const feature of features) {
      const route = children.find((r) => (r.handle as { featureId?: string } | undefined)?.featureId === feature.id);
      expect(route, feature.id).toBeDefined();
      if (feature.path === '/') expect(route?.index).toBe(true);
      else expect(route?.path).toBe(feature.path.slice(1));
    }
    expect(children.at(-1)?.path).toBe('*');
  });

  it('render the shell with the menu and footer generated from the registry', async () => {
    stubBackend();
    const user = userEvent.setup();
    const { router } = renderRoutes(buildRoutes(), '/');

    // Lazy pages: on a cold run (CI) their modules are transformed on first use, which can take longer than findBy's default second.
    expect(await screen.findByRole('heading', { level: 1, name: t('home:greetingNamed', { name: 'Alex Example' }) }, { timeout: 5000 })).toBeInTheDocument();
    const nav = screen.getByRole('navigation', { name: t('shell.mainNavigation') });
    for (const feature of features.filter((f) => f.nav)) {
      expect(within(nav).getByRole('link', { name: t(`${feature.id}:nav.title`) })).toBeInTheDocument();
    }
    expect(within(nav).queryByRole('link', { name: t('about:nav.title') })).not.toBeInTheDocument();
    expect(within(screen.getByRole('contentinfo')).getByRole('link', { name: t('about:nav.title') })).toBeInTheDocument();

    await user.click(within(nav).getByRole('link', { name: t('settings:nav.title') }));
    expect(await screen.findByRole('heading', { level: 1, name: t('settings:title') }, { timeout: 5000 })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/settings');
    expect(document.title).toBe(t('pageTitle', { page: t('settings:nav.title'), brand: t('brand') }));
  });

  it('show the not-found page for an unknown path, inside the shell', async () => {
    stubBackend();
    renderRoutes(buildRoutes(), '/no-such-page');
    expect(await screen.findByRole('heading', { level: 1, name: t('notFound.title') })).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: t('shell.mainNavigation') })).toBeInTheDocument();
  });

  it('show the sign-in screen and translated login error when OIDC login is enabled and signed out', async () => {
    stubApi({
      'GET /api/v1/info': () =>
        json({
          name: 'cvenhanced',
          version: '1.0.0',
          commit: 'abc1234',
          env: 'prod',
          login_enabled: true,
          owner_mode: false,
          ai_configured: false,
          ai_provider: null,
        }),
      'GET /api/v1/me': () => apiError('LOGIN_REQUIRED', 1002, 401),
      'POST /api/auth/refresh': () => apiError('LOGIN_REQUIRED', 1002, 401),
    });

    renderRoutes(buildRoutes(), '/jobs?login_error=not_allowed&tab=active');
    expect(await screen.findByRole('heading', { level: 1, name: t('auth.signInTitle') })).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent(t('auth.errors.not_allowed'));
    const link = screen.getByRole('link', { name: t('auth.signInButton') });
    expect(link).toHaveAttribute('href', '/api/auth/login?return_to=%2Fjobs%3Ftab%3Dactive');
    expect(screen.queryByRole('link', { name: t('settings:nav.title') })).not.toBeInTheDocument();
  });

  it('show the sign-out button in the header when signed in via an OIDC session', async () => {
    const calls = stubApi({
      'GET /api/v1/info': () =>
        json({
          name: 'cvenhanced',
          version: '1.0.0',
          commit: 'abc1234',
          env: 'prod',
          login_enabled: true,
          owner_mode: false,
          ai_configured: false,
          ai_provider: null,
        }),
      'GET /api/v1/me': () => json({ ...owner, auth_method: 'session' }),
      'GET /api/v1/tokens': () => json({ items: [], next_cursor: null }),
      'POST /api/auth/logout': () => json({ logoutUrl: '' }),
    });

    renderRoutes(buildRoutes(), '/');
    const signOut = await screen.findByRole('button', { name: t('auth.signOut') }, { timeout: 5000 });
    expect(signOut).toBeInTheDocument();
    expect(calls.some((c) => c.path === '/api/v1/me')).toBe(true);
  });

  it('renders the structured top menubar outside the banner on desktop viewports', async () => {
    stubBackend();
    const matchMediaSpy = vi.spyOn(window, 'matchMedia').mockImplementation((query: string) =>
      ({
        matches: query.includes('min-width'),
        media: query,
        onchange: null,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        dispatchEvent: () => false,
      }) as unknown as MediaQueryList,
    );
    try {
      const user = userEvent.setup();
      const { router } = renderRoutes(buildRoutes(), '/');
      expect(await screen.findByRole('heading', { level: 1 }, { timeout: 5000 })).toBeInTheDocument();

      const nav = screen.getByRole('navigation', { name: t('shell.mainNavigation') });
      expect(nav.closest('header')).toBeNull();
      expect(nav.closest('.cve-topbar-row')).not.toBeNull();
      expect(screen.getAllByRole('navigation', { name: t('shell.mainNavigation') })).toHaveLength(1);
      for (const feature of features.filter((f) => f.nav)) {
        expect(within(nav).getByRole('link', { name: t(`${feature.id}:nav.title`) })).toBeInTheDocument();
      }
      await user.click(within(nav).getByRole('link', { name: t('settings:nav.title') }));
      expect(await screen.findByRole('heading', { level: 1, name: t('settings:title') }, { timeout: 5000 })).toBeInTheDocument();
      expect(router.state.location.pathname).toBe('/settings');
    } finally {
      matchMediaSpy.mockRestore();
    }
  });
});
