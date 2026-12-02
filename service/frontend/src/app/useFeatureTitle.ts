import { useTranslation } from 'react-i18next';
import type { AnyFeatureManifest } from '@/shared/registry';

type UntypedT = (key: string, options: { ns: string }) => string;

/** A feature's name in the interface language (its titleKey was type-checked in its manifest). */
export function useFeatureTitle(feature: AnyFeatureManifest): string {
  const { t } = useTranslation();
  return (t as unknown as UntypedT)(feature.titleKey, { ns: feature.id });
}
