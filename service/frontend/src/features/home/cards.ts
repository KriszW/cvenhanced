import {
  IconBellRinging,
  IconBriefcase,
  IconCompass,
  IconFileCv,
  IconFileImport,
  IconPuzzle,
  IconRadar2,
  IconSparkles,
  IconWand,
  type Icon,
} from '@tabler/icons-react';
import type { FeatureStatus } from '@/shared/registry';

export interface HomeCard {
  key:
    | 'mainCv'
    | 'importCv'
    | 'improveCv'
    | 'discover'
    | 'searchProfile'
    | 'alerts'
    | 'jobs'
    | 'tailored'
    | 'extension';
  icon: Icon;
  /** Where the card leads once its feature exists. */
  path: `/${string}`;
  status: FeatureStatus;
  /** The button's text when it is not "Open <title>" (a message key of the home namespace). */
  action?: 'pairExtension';
}

// The areas of the app, each linking to its page. The extension has no page of its own: it is
// loaded into the browser and paired in Settings, so its card leads there.
export const homeCards: readonly HomeCard[] = [
  { key: 'mainCv', icon: IconFileCv, path: '/cv', status: 'ready' },
  { key: 'importCv', icon: IconFileImport, path: '/cv-import', status: 'ready' },
  { key: 'improveCv', icon: IconWand, path: '/cv-suggestions', status: 'ready' },
  { key: 'discover', icon: IconCompass, path: '/discover', status: 'ready' },
  { key: 'searchProfile', icon: IconRadar2, path: '/search-profile', status: 'ready' },
  { key: 'alerts', icon: IconBellRinging, path: '/alerts', status: 'ready' },
  { key: 'jobs', icon: IconBriefcase, path: '/jobs', status: 'ready' },
  { key: 'tailored', icon: IconSparkles, path: '/tailoring', status: 'ready' },
  { key: 'extension', icon: IconPuzzle, path: '/settings', status: 'ready', action: 'pairExtension' },
];
