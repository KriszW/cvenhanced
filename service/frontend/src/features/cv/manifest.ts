import { IconFileCv } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const cvManifest = defineFeature({
  id: 'cv',
  titleKey: 'nav.title',
  category: 'cv',
  icon: IconFileCv,
  path: '/cv',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./CvEditorPage')),
});
