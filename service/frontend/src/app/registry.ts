import { aboutManifest } from '@/features/about/manifest';
import { alertsManifest } from '@/features/alerts/manifest';
import { answersManifest } from '@/features/answers/manifest';
import { cvImportManifest } from '@/features/cv-import/manifest';
import { cvSuggestionsManifest } from '@/features/cv-suggestions/manifest';
import { cvManifest } from '@/features/cv/manifest';
import { discoverManifest } from '@/features/discover/manifest';
import { homeManifest } from '@/features/home/manifest';
import { inboxManifest } from '@/features/inbox/manifest';
import { jobsManifest } from '@/features/jobs/manifest';
import { profileManifest } from '@/features/profile/manifest';
import { searchProfileManifest } from '@/features/search-profile/manifest';
import { settingsManifest } from '@/features/settings/manifest';
import { sourcesManifest } from '@/features/sources/manifest';
import { tailoringManifest } from '@/features/tailoring/manifest';

/**
 * Every feature of the app, in menu order within each category. Routes, the menu, the footer
 * links and the message namespaces are generated from this list: adding a feature's manifest here
 * is the only change navigation needs.
 */
export const features = [
  homeManifest,
  cvManifest,
  cvImportManifest,
  cvSuggestionsManifest,
  discoverManifest,
  searchProfileManifest,
  sourcesManifest,
  alertsManifest,
  jobsManifest,
  tailoringManifest,
  answersManifest,
  inboxManifest,
  profileManifest,
  settingsManifest,
  aboutManifest,
] as const;

export type AppFeature = (typeof features)[number];
export type FeatureId = AppFeature['id'];
