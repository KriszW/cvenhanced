import type { Icon } from '@tabler/icons-react';
import type { ComponentType, LazyExoticComponent } from 'react';
import type { Locale } from '../i18n';
import type { SlotContributions } from './slots';

/** How far a feature is: shown as a badge next to its menu entry and on home cards. */
export type FeatureStatus = 'ready' | 'beta' | 'coming-soon';

/** Menu sections, in this order. */
export const featureCategories = ['overview', 'cv', 'discover', 'applications', 'account', 'system'] as const;
export type FeatureCategory = (typeof featureCategories)[number];

/**
 * What a route needs. `signed-in`: any identity of the owner (local-owner mode or, later, a
 * session); `public`: none. Permission names join when the backend has some (ORGANIZER §12).
 */
export type Permission = 'public' | 'signed-in';

/** Every feature's message file has a `nav.title`: its name in menus and the page title. */
export interface FeatureMessages {
  nav: { title: string };
}

/** Dotted paths of the string leaves of a message file, e.g. `nav.title`. */
export type MessageKey<M> = {
  [K in keyof M & string]: M[K] extends string ? K : `${K}.${MessageKey<M[K]>}`;
}[keyof M & string];

/** What the shell needs of any feature (routes, menu, footer, message namespaces). */
export interface AnyFeatureManifest {
  /** Also the feature's i18next namespace and folder name (src/features/<id>). */
  id: string;
  /** Key in the feature's own namespace for its name in menus and the page title. */
  titleKey: string;
  category: FeatureCategory;
  icon: Icon;
  /** Absolute path; '/' is the home page. */
  path: `/${string}`;
  permission: Permission;
  status: FeatureStatus;
  /** Shown in the main navigation (false: linked from the footer instead). */
  nav: boolean;
  messages: Record<Locale, FeatureMessages>;
  page: LazyExoticComponent<ComponentType>;
  /** Components this feature contributes to other features' slots (see ./slots). */
  slots?: SlotContributions;
}

export interface FeatureManifest<Id extends string, M extends FeatureMessages> extends AnyFeatureManifest {
  id: Id;
  titleKey: MessageKey<M>;
  messages: Record<Locale, M>;
}

/**
 * Declares a feature. The Hungarian messages must have every key of the English ones (a missing
 * key fails the type check; an extra one fails the message parity test).
 */
export function defineFeature<const Id extends string, M extends FeatureMessages>(
  manifest: Omit<FeatureManifest<Id, M>, 'messages'> & { messages: { en: M; hu: NoInfer<M>; de: NoInfer<M> } },
): FeatureManifest<Id, M> {
  return manifest;
}
