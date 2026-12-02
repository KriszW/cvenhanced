import { Alert, Button, Stack, Text, Title } from '@mantine/core';
import { IconAlertCircle, IconLock, IconLogin } from '@tabler/icons-react';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useSearchParams } from 'react-router';
import { loginUrl } from './queries';

type LoginErrorCode = 'cancelled' | 'invalid_request' | 'not_allowed' | 'unavailable' | 'failed';

const knownErrors: ReadonlySet<string> = new Set<LoginErrorCode>([
  'cancelled',
  'invalid_request',
  'not_allowed',
  'unavailable',
  'failed',
]);

function loginErrorCode(raw: string | null): LoginErrorCode | null {
  if (!raw) return null;
  return knownErrors.has(raw) ? (raw as LoginErrorCode) : 'failed';
}

/** Shown in place of protected pages when OIDC sign-in is enabled and the caller is signed out. */
export function SignInScreen(): JSX.Element {
  const { t } = useTranslation();
  const location = useLocation();
  const [params] = useSearchParams();
  const errCode = loginErrorCode(params.get('login_error'));

  const nextParams = new URLSearchParams(location.search);
  nextParams.delete('login_error');
  const query = nextParams.toString();
  const returnTo = `${location.pathname}${query ? `?${query}` : ''}`;

  return (
    <div className="cve-signin-stage">
      <div className="cve-signin-backdrop" aria-hidden />
      <div className="cve-signin-panel" data-testid="sign-in-screen">
        <Stack gap="md" align="flex-start">
          <span className="cve-signin-icon" aria-hidden>
            <IconLock size={22} stroke={1.75} aria-hidden />
          </span>
          <Title order={1}>{t('auth.signInTitle')}</Title>
          <Text className="cve-signin-body">{t('auth.signInBody')}</Text>
          {errCode ? (
            <Alert
              color="red"
              variant="light"
              icon={<IconAlertCircle size={18} aria-hidden />}
              w="100%"
              role="alert"
            >
              {t(`auth.errors.${errCode}`)}
            </Alert>
          ) : null}
          <Button
            component="a"
            href={loginUrl(returnTo)}
            leftSection={<IconLogin size={18} aria-hidden />}
            size="md"
            fullWidth
            mt="xs"
          >
            {t('auth.signInButton')}
          </Button>
        </Stack>
      </div>
    </div>
  );
}
