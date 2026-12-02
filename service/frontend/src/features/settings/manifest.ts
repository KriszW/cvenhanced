import { IconSettings } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const settingsManifest = defineFeature({
  id: 'settings',
  titleKey: 'nav.title',
  category: 'account',
  icon: IconSettings,
  path: '/settings',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./SettingsPage')),
});
