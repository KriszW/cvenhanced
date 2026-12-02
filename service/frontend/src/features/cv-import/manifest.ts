import { IconFileImport } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const cvImportManifest = defineFeature({
  id: 'cv-import',
  titleKey: 'nav.title',
  category: 'cv',
  icon: IconFileImport,
  path: '/cv-import',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./ImportPage')),
});
