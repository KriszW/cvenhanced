import { IconMessageQuestion } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const answersManifest = defineFeature({
  id: 'answers',
  titleKey: 'nav.title',
  category: 'applications',
  icon: IconMessageQuestion,
  path: '/answers',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./AnswersPage')),
});
