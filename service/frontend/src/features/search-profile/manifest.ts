import { IconRadar2 } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const searchProfileManifest = defineFeature({
  id: 'search-profile',
  titleKey: 'nav.title',
  category: 'discover',
  icon: IconRadar2,
  path: '/search-profile',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./SearchProfilePage')),
});
