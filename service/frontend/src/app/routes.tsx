import type { RouteObject } from 'react-router';
import type { AnyFeatureManifest } from '@/shared/registry';
import { AppLayout } from './AppLayout';
import { FeatureRoute } from './FeatureRoute';
import { features } from './registry';
import { NotFoundPage, RouteError } from './RouteError';

function featureRoute(feature: AnyFeatureManifest): RouteObject {
  const element = <FeatureRoute feature={feature} />;
  const errorElement = <RouteError />;
  const handle = { featureId: feature.id };
  if (feature.path === '/') return { index: true, element, errorElement, handle };
  return { path: feature.path.slice(1), element, errorElement, handle };
}

/** The app's routes, generated from the registry: one per feature, inside the shell. */
export function buildRoutes(list: readonly AnyFeatureManifest[] = features): RouteObject[] {
  return [
    {
      path: '/',
      element: <AppLayout />,
      errorElement: <RouteError />,
      children: [...list.map(featureRoute), { path: '*', element: <NotFoundPage /> }],
    },
  ];
}
