// The texts the tests look for come from the app's own message files, never typed again here.
import about from '../../src/features/about/locales/en.json';
import alerts from '../../src/features/alerts/locales/en.json';
import answers from '../../src/features/answers/locales/en.json';
import cv from '../../src/features/cv/locales/en.json';
import cvImport from '../../src/features/cv-import/locales/en.json';
import cvSuggestions from '../../src/features/cv-suggestions/locales/en.json';
import discover from '../../src/features/discover/locales/en.json';
import home from '../../src/features/home/locales/en.json';
import inbox from '../../src/features/inbox/locales/en.json';
import jobs from '../../src/features/jobs/locales/en.json';
import profile from '../../src/features/profile/locales/en.json';
import searchProfile from '../../src/features/search-profile/locales/en.json';
import settingsDe from '../../src/features/settings/locales/de.json';
import settings from '../../src/features/settings/locales/en.json';
import settingsHu from '../../src/features/settings/locales/hu.json';
import sources from '../../src/features/sources/locales/en.json';
import tailoring from '../../src/features/tailoring/locales/en.json';
import common from '../../src/shared/i18n/locales/en/common.json';
import errors from '../../src/shared/i18n/locales/en/errors.json';

export const en = {
  about,
  alerts,
  answers,
  common,
  cv,
  cvImport,
  cvSuggestions,
  discover,
  errors,
  home,
  inbox,
  jobs,
  profile,
  searchProfile,
  settings,
  sources,
  tailoring,
};
export const hu = { settings: settingsHu };
export const de = { settings: settingsDe };

/** Fills {{name}} placeholders the way i18next does. */
export function fill(text: string, values: Record<string, string>): string {
  return text.replace(/\{\{(\w+)\}\}/g, (_, key: string) => values[key] ?? '');
}

/** A name no other run of the suite uses. */
export function unique(prefix: string): string {
  return `${prefix} ${Date.now().toString(36)}${Math.floor(Math.random() * 1e4).toString(36)}`;
}
