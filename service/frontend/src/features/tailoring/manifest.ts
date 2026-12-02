import { IconSparkles } from '@tabler/icons-react';
import { defineFeature, lazyPage } from '@/shared/registry';
import de from './locales/de.json';
import en from './locales/en.json';
import hu from './locales/hu.json';
import TailorSlot from './TailorSlot';

export const tailoringManifest = defineFeature({
  id: 'tailoring',
  titleKey: 'nav.title',
  category: 'applications',
  icon: IconSparkles,
  path: '/tailoring',
  permission: 'signed-in',
  status: 'ready',
  nav: true,
  messages: { en, hu, de },
  page: lazyPage(() => import('./TailoringPage')),
  // "Tailor CV" on a listing's page: the jobs feature renders the slot and never imports this one.
  slots: { 'jobs.listing.actions': TailorSlot },
});
