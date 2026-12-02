import { ActionIcon, Anchor, AppShell, Burger, Group, Text, Tooltip, useMantineTheme } from '@mantine/core';
import { useDisclosure, useMediaQuery } from '@mantine/hooks';
import { IconLogout } from '@tabler/icons-react';
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useState, type JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Outlet } from 'react-router';
import { onSessionEvent, setLoginEnabled } from '@/shared/api/client';
import { isApiError } from '@/shared/api/errors';
import { useInfo } from '@/shared/api/queries';
import { useSignOut } from '@/shared/auth/mutations';
import { meQueryKey, useMe } from '@/shared/auth/queries';
import { SignInScreen } from '@/shared/auth/SignInScreen';
import type { AnyFeatureManifest } from '@/shared/registry';
import { useSlot } from '@/shared/registry';
import { LoadingState } from '@/shared/ui/LoadingState';
import { ColorSchemeToggle } from './ColorSchemeToggle';
import { Navigation } from './Navigation';
import { features } from './registry';
import { useFeatureTitle } from './useFeatureTitle';

function BrandMark() {
  return (
    <svg
      width={26}
      height={26}
      viewBox="0 0 28 28"
      fill="none"
      aria-hidden
      className="cve-brand-mark"
    >
      <rect x={3} y={2.5} width={18} height={23} rx={3.5} stroke="currentColor" strokeWidth={1.8} />
      <path d="M8 9.5H16" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" />
      <path d="M8 14H14.5" stroke="currentColor" strokeWidth={1.6} strokeLinecap="round" opacity={0.72} />
      <path d="M8 18.5H12.5" stroke="currentColor" strokeWidth={1.6} strokeLinecap="round" opacity={0.52} />
      <path
        d="M17.5 21.5L24.5 14.5M24.5 14.5H20.2M24.5 14.5V18.8"
        stroke="currentColor"
        strokeWidth={1.9}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function FooterLink({ feature }: { feature: AnyFeatureManifest }) {
  const title = useFeatureTitle(feature);
  return (
    <Anchor component={Link} to={feature.path} className="cve-footer-link" underline="hover">
      {title}
    </Anchor>
  );
}

/** The shell: editorial top menubar on desktop, slide-out drawer on mobile, page canvas, and quiet footer. */
export function AppLayout(): JSX.Element {
  const { t } = useTranslation();
  const theme = useMantineTheme();
  const queryClient = useQueryClient();
  const [opened, { toggle, close }] = useDisclosure(false);
  const [sessionEnded, setSessionEnded] = useState(false);
  const isDesktop = useMediaQuery(`(min-width: ${theme.breakpoints.sm})`, true, { getInitialValueInEffect: false });
  const footerFeatures = features.filter((f) => !f.nav);
  // SLOT "shell.header": what features put next to the colour-scheme switch (the inbox's bell).
  const headerItems = useSlot('shell.header');

  const info = useInfo();
  const loginEnabled = info.data?.login_enabled === true;
  const me = useMe({ enabled: !info.isPending });
  const signOut = useSignOut();

  useEffect(() => {
    setLoginEnabled(loginEnabled);
    return () => {
      setLoginEnabled(false);
    };
  }, [loginEnabled]);

  useEffect(
    () =>
      onSessionEvent((event) => {
        if (event === 'ended') {
          setSessionEnded(true);
          queryClient.removeQueries({ queryKey: meQueryKey });
        } else {
          setSessionEnded(false);
          void queryClient.invalidateQueries({ queryKey: meQueryKey });
        }
      }),
    [queryClient],
  );

  const authLoading = info.isPending || (loginEnabled && me.isPending && !sessionEnded);
  const unauthenticated =
    loginEnabled && (sessionEnded || (me.isError && isApiError(me.error) && me.error.httpStatus === 401));
  const signedOut = authLoading || unauthenticated;
  const showSignOut = loginEnabled && !signedOut && me.data?.auth_method === 'session';
  const showDesktopMenu = isDesktop && !unauthenticated;

  return (
    <AppShell
      className={showDesktopMenu ? 'cve-shell--with-topbar' : undefined}
      header={{ height: showDesktopMenu ? 50 : 54 }}
      footer={{ height: 44 }}
      navbar={{
        width: 272,
        breakpoint: 'sm',
        collapsed: { mobile: unauthenticated || !opened, desktop: true },
      }}
      padding={0}
    >
      <AppShell.Header className="cve-header">
        <div className="cve-header-bar">
          <div className="cve-header-inner">
            <Group gap="sm" wrap="nowrap">
              {unauthenticated ? null : (
                <Burger
                  opened={opened}
                  onClick={toggle}
                  hiddenFrom="sm"
                  size="sm"
                  aria-label={opened ? t('shell.closeNavigation') : t('shell.openNavigation')}
                  aria-expanded={opened}
                  aria-controls="app-navigation"
                />
              )}
              <Link to="/" aria-label={t('shell.home')} className="cve-brand-link">
                <BrandMark />
                <span className="cve-brand-wordmark">{t('brand')}</span>
              </Link>
            </Group>
            <Group gap="xs" wrap="nowrap">
              {signedOut
                ? null
                : headerItems.map((HeaderItem, i) => <HeaderItem key={i} />)}
              <ColorSchemeToggle />
              {showSignOut ? (
                <Tooltip label={t('auth.signOut')}>
                  <ActionIcon
                    variant="default"
                    size="lg"
                    aria-label={t('auth.signOut')}
                    loading={signOut.isPending}
                    onClick={() => {
                      signOut.mutate();
                    }}
                  >
                    <IconLogout size={18} aria-hidden />
                  </ActionIcon>
                </Tooltip>
              ) : null}
            </Group>
          </div>
        </div>
      </AppShell.Header>

      {showDesktopMenu ? (
        <div className="cve-topbar-row">
          <div className="cve-topbar-inner">
            <nav id="app-navigation" aria-label={t('shell.mainNavigation')} className="cve-topbar-nav">
              <Navigation features={features} variant="topbar" onNavigate={close} />
            </nav>
          </div>
        </div>
      ) : null}

      {/* Mobile slide-out navigation drawer: omitted on desktop where the top menubar owns #app-navigation. */}
      {isDesktop ? null : (
        <AppShell.Navbar
          p="md"
          id="app-navigation"
          aria-label={t('shell.mainNavigation')}
          inert={unauthenticated || !opened}
          className="cve-navbar"
        >
          {unauthenticated ? null : <Navigation features={features} variant="drawer" onNavigate={close} />}
        </AppShell.Navbar>
      )}

      <AppShell.Main id="main" className="cve-main">
        <div className="cve-main-inner">
          {authLoading ? <LoadingState /> : unauthenticated ? <SignInScreen /> : <Outlet />}
        </div>
      </AppShell.Main>

      <AppShell.Footer className="cve-footer">
        <div className="cve-footer-inner">
          <Text className="cve-footer-brand">{t('brand')}</Text>
          {unauthenticated ? null : (
            <Group gap="md" wrap="nowrap">
              {footerFeatures.map((feature) => (
                <FooterLink key={feature.id} feature={feature} />
              ))}
            </Group>
          )}
        </div>
      </AppShell.Footer>
    </AppShell>
  );
}
