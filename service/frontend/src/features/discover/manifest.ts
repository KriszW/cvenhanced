import { IconCompass } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const discoverManifest = defineFeature({
  id: 'discover',
  titleKey: 'nav.title',
  category: 'discover',
  icon: IconCompass,
  path: '/discover',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./DiscoverPage')),
});
