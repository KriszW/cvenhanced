import { Alert, Button, Container, Group, Paper, PasswordInput, Select, Stack, Switch, Text, TextInput, Title } from '@mantine/core';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  callWorker,
  ExtensionError,
  isColorScheme,
  TOKEN_PATTERN,
  type ColorSchemeSetting,
  type ConnectionStatus,
  type Language,
  type SettingsView,
} from '../shared/messages';
import { hostPermissionFor, normaliseBackendUrl } from '../shared/settings';
import { statusText, useErrorText } from '../shared/ui/app';

type Notice = { kind: 'success' | 'error' | 'warning'; text: string } | null;

/** Asks for the backend's host permission. Must run inside the click (a user gesture). */
async function requestHostPermission(origin: string): Promise<boolean> {
  try {
    return await chrome.permissions.request({ origins: [hostPermissionFor(origin)] });
  } catch {
    return false;
  }
}

export function OptionsApp() {
  const { t } = useTranslation();
  const errorText = useErrorText();
  const [settings, setSettings] = useState<SettingsView | null>(null);
  const [backendUrl, setBackendUrl] = useState('');
  const [token, setToken] = useState('');
  const [fieldError, setFieldError] = useState<{ backend?: string; token?: string }>({});
  const [notice, setNotice] = useState<Notice>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    callWorker('settings/get', {})
      .then((view) => {
        setSettings(view);
        setBackendUrl(view.backendUrl);
      })
      .catch(() => {
        setNotice({ kind: 'error', text: t('errors.internal') });
      });
  }, [t]);

  const dirty = settings !== null && (backendUrl.trim() !== settings.backendUrl || token.trim() !== '');

  /** Validates, asks for the host permission (in the click) and saves. False when it could not. */
  const save = async (): Promise<boolean> => {
    const origin = normaliseBackendUrl(backendUrl);
    const nextToken = token.trim();
    const errors: { backend?: string; token?: string } = {};
    if (origin === null) errors.backend = t('errors.invalid_backend_url');
    if (nextToken !== '' && !TOKEN_PATTERN.test(nextToken)) errors.token = t('errors.invalid_token');
    setFieldError(errors);
    if (origin === null || errors.token !== undefined) return false;

    const granted = await requestHostPermission(origin);
    const previous = settings?.backendUrl;
    const view = await callWorker('settings/save', nextToken === '' ? { backendUrl: origin } : { backendUrl: origin, token: nextToken });
    if (previous !== undefined && previous !== origin) {
      await chrome.permissions.remove({ origins: [hostPermissionFor(previous)] }).catch(() => false);
    }
    setSettings(view);
    setBackendUrl(view.backendUrl);
    setToken('');
    if (!granted) {
      setNotice({ kind: 'warning', text: t('options.connection.permissionDenied', { origin }) });
      return false;
    }
    return true;
  };

  const describe = (status: ConnectionStatus): Notice => {
    if (status.state === 'connected') {
      return {
        kind: 'success',
        text:
          status.displayName === ''
            ? t('options.connection.resultConnectedNoName')
            : t('options.connection.resultConnected', { name: status.displayName }),
      };
    }
    if (status.state === 'not_paired') return { kind: 'warning', text: t('errors.not_paired') };
    return { kind: 'error', text: status.error === 'api' ? statusText(t, status.statusName) : t(`errors.${status.error}`) };
  };

  const run = (action: () => Promise<void>) => {
    setBusy(true);
    setNotice(null);
    action()
      .catch((error: unknown) => {
        setNotice({ kind: 'error', text: error instanceof ExtensionError ? errorText(error) : t('errors.internal') });
      })
      .finally(() => {
        setBusy(false);
      });
  };

  const onSave = () => {
    run(async () => {
      if (await save()) setNotice({ kind: 'success', text: t('options.connection.saved') });
    });
  };

  const onTest = () => {
    run(async () => {
      if (dirty && !(await save())) return;
      setNotice(describe(await callWorker('connection/check', { force: true })));
    });
  };

  const onForget = () => {
    run(async () => {
      setSettings(await callWorker('settings/forgetToken', {}));
      setNotice({ kind: 'success', text: t('options.connection.forgotten') });
    });
  };

  const onLanguage = (value: string | null) => {
    const language: Language | null = value === 'en' || value === 'hu' ? value : null;
    run(async () => {
      setSettings(await callWorker('settings/language', { language }));
    });
  };

  const onColorScheme = (value: string | null) => {
    const colorScheme: ColorSchemeSetting = isColorScheme(value) ? value : 'system';
    run(async () => {
      setSettings(await callWorker('settings/colorScheme', { colorScheme }));
    });
  };

  const onAutoApplied = (enabled: boolean) => {
    run(async () => {
      setSettings(await callWorker('settings/autoApplied', { enabled }));
    });
  };

  return (
    <Container size="sm" py="lg" component="main">
      <Stack gap="lg">
        <Title order={1}>{t('options.pageTitle')}</Title>

        <Paper component="section" withBorder p="md" aria-labelledby="connection-heading">
          <Stack gap="sm">
            <Title order={2} size="h3" id="connection-heading">
              {t('options.connection.heading')}
            </Title>
            <Text size="sm">{t('options.connection.intro')}</Text>
            <TextInput
              label={t('options.connection.backendLabel')}
              description={t('options.connection.backendDescription')}
              value={backendUrl}
              error={fieldError.backend}
              onChange={(e) => {
                setBackendUrl(e.currentTarget.value);
              }}
              autoComplete="url"
              spellCheck={false}
            />
            <PasswordInput
              label={t('options.connection.tokenLabel')}
              description={t('options.connection.tokenDescription')}
              placeholder={t('options.connection.tokenPlaceholder')}
              value={token}
              error={fieldError.token}
              onChange={(e) => {
                setToken(e.currentTarget.value);
              }}
              autoComplete="off"
              spellCheck={false}
            />
            <Text size="sm" data-testid="token-state">
              {settings?.paired === true ? t('options.connection.tokenSaved') : t('options.connection.tokenMissing')}
            </Text>
            <Group gap="xs">
              <Button onClick={onSave} loading={busy} disabled={settings === null}>
                {t('options.connection.save')}
              </Button>
              <Button variant="default" onClick={onTest} disabled={busy || settings === null}>
                {t('options.connection.test')}
              </Button>
              <Button variant="default" color="red" onClick={onForget} disabled={busy || settings?.paired !== true}>
                {t('options.connection.forget')}
              </Button>
            </Group>
            {notice !== null ? (
              <Alert
                color={notice.kind === 'success' ? 'brand' : notice.kind === 'warning' ? 'accent' : 'red'}
                variant="light"
                role={notice.kind === 'error' ? 'alert' : 'status'}
                data-testid="connection-result"
              >
                {notice.text}
              </Alert>
            ) : null}
          </Stack>
        </Paper>

        <Paper component="section" withBorder p="md" aria-labelledby="language-heading">
          <Stack gap="sm">
            <Title order={2} size="h3" id="language-heading">
              {t('options.language.heading')}
            </Title>
            <Select
              label={t('options.language.label')}
              data={[
                { value: 'browser', label: t('options.language.browser') },
                { value: 'en', label: t('options.language.en') },
                { value: 'hu', label: t('options.language.hu') },
              ]}
              value={settings?.language ?? 'browser'}
              allowDeselect={false}
              onChange={onLanguage}
              disabled={settings === null}
            />
          </Stack>
        </Paper>

        <Paper component="section" withBorder p="md" aria-labelledby="appearance-heading">
          <Stack gap="sm">
            <Title order={2} size="h3" id="appearance-heading">
              {t('options.appearance.heading')}
            </Title>
            <Select
              label={t('options.appearance.label')}
              description={t('options.appearance.description')}
              data={[
                { value: 'system', label: t('options.appearance.system') },
                { value: 'light', label: t('options.appearance.light') },
                { value: 'dark', label: t('options.appearance.dark') },
              ]}
              value={settings?.colorScheme ?? 'system'}
              allowDeselect={false}
              onChange={onColorScheme}
              disabled={settings === null}
            />
          </Stack>
        </Paper>

        <Paper component="section" withBorder p="md" aria-labelledby="applications-heading">
          <Stack gap="sm">
            <Title order={2} size="h3" id="applications-heading">
              {t('options.applications.heading')}
            </Title>
            <Switch
              label={t('options.applications.auto')}
              description={t('options.applications.autoDescription')}
              checked={settings?.autoApplied ?? true}
              disabled={settings === null}
              onChange={(event) => {
                onAutoApplied(event.currentTarget.checked);
              }}
            />
          </Stack>
        </Paper>

        <Paper component="section" withBorder p="md" aria-labelledby="privacy-heading">
          <Stack gap="sm">
            <Title order={2} size="h3" id="privacy-heading">
              {t('options.privacy.heading')}
            </Title>
            <Text size="sm">{t('options.privacy.body')}</Text>
          </Stack>
        </Paper>
      </Stack>
    </Container>
  );
}
