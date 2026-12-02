import { IconBell } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import InboxBell from './InboxBell';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

export const inboxManifest = defineFeature({
  id: 'inbox',
  titleKey: 'nav.title',
  category: 'account',
  icon: IconBell,
  path: '/inbox',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./InboxPage')),
  // The bell with the unread count in the shell's header: the shell renders the slot and never
  // imports this feature.
  slots: { 'shell.header': InboxBell },
});
