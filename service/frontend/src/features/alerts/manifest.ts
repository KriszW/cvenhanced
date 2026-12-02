import { IconBellRinging } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const alertsManifest = defineFeature({
  id: 'alerts',
  titleKey: 'nav.title',
  category: 'discover',
  icon: IconBellRinging,
  path: '/alerts',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./AlertsPage')),
});
