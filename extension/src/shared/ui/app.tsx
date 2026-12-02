// Shared frame of the side panel and the options page: theme (in the colour scheme the owner
// chose, or the browser's), i18n, language and scheme changes, the worker's page events and the
// translated error text.
import { MantineProvider, type MantineColorSchemeManager } from '@mantine/core';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { I18nextProvider, useTranslation } from 'react-i18next';
import type { i18n } from 'i18next';
import { changeLanguage, initI18n } from '../i18n';
import {
  callWorker,
  ExtensionError,
  isFromWorker,
  validatePageEvent,
  type ColorSchemeSetting,
  type PageEventMessage,
  type SettingsView,
} from '../messages';
import { languageFromBrowser } from '../settings';
import { cssVariablesResolver, theme } from '../../theme';

async function readSettings(): Promise<SettingsView | null> {
  try {
    return await callWorker('settings/get', {});
  } catch {
    return null;
  }
}

export function effectiveLanguage(settings: SettingsView | null) {
  return settings?.language ?? languageFromBrowser(chrome.i18n.getUILanguage());
}

/** Calls `handler` for every valid event the service worker broadcasts. */
export function usePageEvents(handler: (event: PageEventMessage) => void): void {
  const latest = useRef(handler);
  useEffect(() => {
    latest.current = handler;
  }, [handler]);
  useEffect(() => {
    const listener = (raw: unknown, sender: chrome.runtime.MessageSender): false => {
      if (!isFromWorker(sender, chrome.runtime.id, chrome.runtime.getURL(''))) return false;
      const event = validatePageEvent(raw);
      if (event !== null) latest.current(event);
      return false;
    };
    chrome.runtime.onMessage.addListener(listener);
    return () => {
      chrome.runtime.onMessage.removeListener(listener);
    };
  }, []);
}

/** The localised text for any error a worker call can throw. */
export function useErrorText(): (error: unknown) => string {
  const { t } = useTranslation();
  return (error: unknown) => {
    if (!(error instanceof ExtensionError)) return t('errors.internal');
    if (error.code === 'api') return statusText(t, error.statusName);
    return t(`errors.${error.code}`);
  };
}

type TFunction = ReturnType<typeof useTranslation>['t'];

const KNOWN_STATUS = [
  'ACCESS_TOKEN_INVALID',
  'LOGIN_REQUIRED',
  'INVALID_AUTHORIZATION_HEADER',
  'UNAVAILABLE',
  'INTERNAL',
  'VALIDATION_FAILED',
  'ORIGIN_NOT_ALLOWED',
  'PAYLOAD_TOO_LARGE',
  'AI_NOT_CONFIGURED',
  'AI_PROVIDER_FAILED',
  'AI_RATE_LIMITED',
  'AI_TIMEOUT',
  'AI_OUTPUT_INVALID',
  'AI_INPUT_TOO_LARGE',
  'AI_KEY_REJECTED',
  'AI_QUOTA_EXHAUSTED',
  'AI_REFUSED',
  'LISTING_NOT_FOUND',
  'LISTING_ARCHIVED',
  'LISTING_TEXT_TOO_LONG',
  'TAILORING_NOT_FOUND',
  'TAILORING_NOT_READY',
  'TAILORING_MAIN_CV_MISSING',
  'COVER_LETTER_NOT_READY',
  'COVER_LETTER_IN_PROGRESS',
  'COVER_LETTER_NOTHING_TRUTHFUL',
  'RENDER_UNAVAILABLE',
  'RENDER_FAILED',
  'RENDER_TIMEOUT',
  'AUTOFILL_FILE_NOT_FOUND',
  'CV_IMPORT_PROFILE_EMPTY',
] as const;

/** The status name of an error the backend answered, or undefined for any other error. */
export function apiStatusOf(error: unknown): string | undefined {
  return error instanceof ExtensionError && error.code === 'api' ? error.statusName : undefined;
}

export function statusText(t: TFunction, statusName: string | undefined): string {
  const known = KNOWN_STATUS.find((name) => name === statusName);
  if (known !== undefined) return t(`statusNames.${known}`);
  return t('statusNames.other', { name: statusName ?? '?' });
}

function SettingsFollower({ instance, onScheme }: { instance: i18n; onScheme: (scheme: ColorSchemeSetting) => void }) {
  usePageEvents((event) => {
    if (event.type !== 'event/settingsChanged') return;
    void readSettings().then((settings) => {
      onScheme(settings?.colorScheme ?? 'system');
      return changeLanguage(instance, effectiveLanguage(settings));
    });
  });
  return null;
}

/**
 * The scheme is the owner's setting, never stored by Mantine: "System" is Mantine's `auto` (it
 * follows prefers-color-scheme as it changes), "Light" and "Dark" force one.
 */
const settingSchemeManager: MantineColorSchemeManager = {
  get: () => 'auto',
  set: () => undefined,
  subscribe: () => undefined,
  unsubscribe: () => undefined,
  clear: () => undefined,
};

/** The scheme a setting shows now ("System" asks the browser). */
export function resolvedScheme(setting: ColorSchemeSetting): 'light' | 'dark' {
  if (setting !== 'system') return setting;
  return typeof window.matchMedia === 'function' && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

export function AppProviders({ instance, colorScheme = 'system', children }: { instance: i18n; colorScheme?: ColorSchemeSetting; children: ReactNode }) {
  const [scheme, setScheme] = useState<ColorSchemeSetting>(colorScheme);
  return (
    <MantineProvider
      theme={theme}
      defaultColorScheme="auto"
      colorSchemeManager={settingSchemeManager}
      {...(scheme === 'system' ? {} : { forceColorScheme: scheme })}
      cssVariablesResolver={cssVariablesResolver}
    >
      <I18nextProvider i18n={instance}>
        <SettingsFollower instance={instance} onScheme={setScheme} />
        {children}
      </I18nextProvider>
    </MantineProvider>
  );
}

/** Starts a page: settings → language and colour scheme → render. */
export async function boot(app: ReactNode, titleKey: 'panel.pageTitle' | 'options.pageTitle'): Promise<void> {
  const settings = await readSettings();
  const instance = await initI18n(effectiveLanguage(settings));
  const colorScheme = settings?.colorScheme ?? 'system';
  // Before the first render, so the page does not flash the other scheme.
  document.documentElement.setAttribute('data-mantine-color-scheme', resolvedScheme(colorScheme));
  document.title = instance.t(titleKey);
  instance.on('languageChanged', () => {
    document.title = instance.t(titleKey);
  });
  const container = document.getElementById('root');
  if (!container) return;
  createRoot(container).render(
    <AppProviders instance={instance} colorScheme={colorScheme}>
      {app}
    </AppProviders>,
  );
}
