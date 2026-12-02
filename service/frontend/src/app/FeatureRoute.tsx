import { useDocumentTitle } from '@mantine/hooks';
import { Suspense, type JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { RequirePermission } from '@/shared/auth/RequirePermission';
import type { AnyFeatureManifest } from '@/shared/registry';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useFeatureTitle } from './useFeatureTitle';

/** One feature's page: its guard, the document title, and the lazy page itself. */
export function FeatureRoute({ feature }: { feature: AnyFeatureManifest }): JSX.Element {
  const { t } = useTranslation();
  const title = useFeatureTitle(feature);
  useDocumentTitle(feature.path === '/' ? t('brand') : t('pageTitle', { page: title, brand: t('brand') }));
  const Page = feature.page;
  return (
    <RequirePermission permission={feature.permission}>
      <Suspense fallback={<LoadingState />}>
        <Page />
      </Suspense>
    </RequirePermission>
  );
}
