import { IconWand } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const cvSuggestionsManifest = defineFeature({
  id: 'cv-suggestions',
  titleKey: 'nav.title',
  category: 'cv',
  icon: IconWand,
  path: '/cv-suggestions',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./SuggestionsPage')),
});
