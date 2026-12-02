import { IconId } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const profileManifest = defineFeature({
  id: 'profile',
  titleKey: 'nav.title',
  category: 'applications',
  icon: IconId,
  path: '/profile',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./ProfilePage')),
});
