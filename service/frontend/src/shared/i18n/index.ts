import i18next, { type i18n as I18n } from 'i18next';
import { initReactI18next } from 'react-i18next';
import commonDe from './locales/de/common.json';
import errorsDe from './locales/de/errors.json';
import commonEn from './locales/en/common.json';
import errorsEn from './locales/en/errors.json';
import commonHu from './locales/hu/common.json';
import errorsHu from './locales/hu/errors.json';

/** The interface languages (D-12); the owner's choice is saved through PATCH /api/v1/me. */
export const locales = ['en', 'hu', 'de'] as const;
export type Locale = (typeof locales)[number];
export const fallbackLocale: Locale = 'en';

/** The shared namespaces; each feature adds its own namespace (its id) through the registry. */
export const sharedMessages = {
  en: { common: commonEn, errors: errorsEn },
  hu: { common: commonHu, errors: errorsHu },
  de: { common: commonDe, errors: errorsDe },
} satisfies Record<Locale, unknown>;

export type SharedResources = (typeof sharedMessages)['en'];
export type Messages = Record<Locale, Record<string, object>>;

const storageKey = 'cve.locale';

export function localeFromTag(tag: string | null | undefined): Locale | null {
  const base = tag?.trim().toLowerCase().split(/[-_]/)[0];
  return locales.find((l) => l === base) ?? null;
}

/** The first of the browser's languages that the app speaks, else English. */
export function browserLocale(languages: readonly string[] = navigator.languages): Locale {
  for (const tag of languages) {
    const locale = localeFromTag(tag);
    if (locale) return locale;
  }
  return fallbackLocale;
}

/**
 * The language to show for the owner: the one the owner saved, else (a new owner, whose stored
 * language is only the default) the browser's.
 */
export function ownerLocale(me: { locale: Locale; locale_saved: boolean }): Locale {
  return me.locale_saved ? me.locale : browserLocale();
}

/** Before the owner is known: the last language shown in this browser, else the browser's. */
export function initialLocale(): Locale {
  return localeFromTag(readStoredLocale()) ?? browserLocale();
}

function readStoredLocale(): string | null {
  try {
    return window.localStorage.getItem(storageKey);
  } catch {
    return null;
  }
}

export function currentLocale(): Locale {
  return localeFromTag(i18next.resolvedLanguage ?? i18next.language) ?? fallbackLocale;
}

/** Switches the interface language at once and remembers it for the next page load. */
export async function applyLocale(locale: Locale): Promise<void> {
  try {
    window.localStorage.setItem(storageKey, locale);
  } catch {
    // Storage may be unavailable (private mode); the language still switches.
  }
  if (currentLocale() !== locale) await i18next.changeLanguage(locale);
}

let initialised = false;

/** Initialises the one i18next instance with the shared and the features' namespaces. */
export function initI18n(featureMessages: Messages): I18n {
  if (initialised) return i18next;
  initialised = true;
  const resources = Object.fromEntries(
    locales.map((locale) => [locale, { ...sharedMessages[locale], ...featureMessages[locale] }]),
  );
  void i18next.use(initReactI18next).init({
    resources,
    lng: initialLocale(),
    fallbackLng: fallbackLocale,
    supportedLngs: locales,
    defaultNS: 'common',
    ns: Object.keys(resources[fallbackLocale] ?? {}),
    interpolation: { escapeValue: false },
    initAsync: false,
    returnNull: false,
  });
  const setDocumentLanguage = (lng: string) => {
    document.documentElement.lang = localeFromTag(lng) ?? fallbackLocale;
  };
  setDocumentLanguage(i18next.language);
  i18next.on('languageChanged', setDocumentLanguage);
  return i18next;
}

export { i18next };
