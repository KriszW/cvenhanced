import { IconPlugConnected } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const sourcesManifest = defineFeature({
  id: 'sources',
  titleKey: 'nav.title',
  category: 'discover',
  icon: IconPlugConnected,
  path: '/sources',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./SourcesPage')),
});
