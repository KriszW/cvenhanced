import { initI18n, locales, type Locale, type Messages, type SharedResources } from '@/shared/i18n';
import { features, type AppFeature } from './registry';

/** All namespaces: the shared ones and one per feature (its id). Typed keys come from here. */
export type AppResources = SharedResources & {
  [F in AppFeature as F['id']]: F['messages']['en'];
};

export function featureMessages(): Messages {
  const byLocale = (locale: Locale) => Object.fromEntries(features.map((f) => [f.id, f.messages[locale]]));
  return Object.fromEntries(locales.map((locale) => [locale, byLocale(locale)])) as Messages;
}

export const i18n = initI18n(featureMessages());
