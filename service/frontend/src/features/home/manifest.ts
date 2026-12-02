import { IconHome } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const homeManifest = defineFeature({
  id: 'home',
  titleKey: 'nav.title',
  category: 'overview',
  icon: IconHome,
  path: '/',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./HomePage')),
});
