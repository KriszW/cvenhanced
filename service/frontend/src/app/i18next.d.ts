import 'i18next';
import type { AppResources } from './i18n';

// Typed message keys: t('missing.key') fails the type check.
declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'common';
    resources: AppResources;
    strictKeyChecks: true;
  }
}
