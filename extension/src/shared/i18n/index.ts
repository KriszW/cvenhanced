// i18next for the side panel and the options page. Every user-visible string comes from
// locales/<language>.json; the keys are typed (i18next.d.ts), so a missing key fails tsc.
import i18next, { type i18n } from 'i18next';
import { initReactI18next } from 'react-i18next';
import type { Language } from '../messages';
import en from './locales/en.json';
import hu from './locales/hu.json';

// Hungarian must have every English key (tsc); i18n.test.ts checks there are no extra ones.
const huChecked: typeof en = hu;

export const resources = {
  en: { translation: en },
  hu: { translation: huChecked },
} as const;

export async function initI18n(language: Language): Promise<i18n> {
  const instance = i18next.createInstance();
  await instance.use(initReactI18next).init({
    lng: language,
    fallbackLng: 'en',
    resources,
    interpolation: { escapeValue: false },
    returnNull: false,
  });
  document.documentElement.lang = language;
  return instance;
}

export async function changeLanguage(instance: i18n, language: Language): Promise<void> {
  await instance.changeLanguage(language);
  document.documentElement.lang = language;
}
