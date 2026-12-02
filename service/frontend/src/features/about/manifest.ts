import { IconInfoCircle } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const aboutManifest = defineFeature({
  id: 'about',
  titleKey: 'nav.title',
  category: 'system',
  icon: IconInfoCircle,
  path: '/about',
  permission: 'public',
  status: 'ready',
  // Linked from the footer, not from the menu.
  nav: false,
  messages: { en, hu, de },
  page: lazyPage(() => import('./AboutPage')),
});
