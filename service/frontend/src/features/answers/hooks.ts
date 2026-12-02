import { useMemo } from 'react';
import { useFormatters } from '@/shared/i18n/format';

/** A language's name in the interface language (Intl), or the tag itself. */
export function useLanguageName(): (tag: string) => string {
  const { locale } = useFormatters();
  return useMemo(() => {
    let names: Intl.DisplayNames | null = null;
    try {
      names = new Intl.DisplayNames([locale], { type: 'language' });
    } catch {
      names = null;
    }
    return (tag: string) => {
      try {
        return names?.of(tag) ?? tag;
      } catch {
        return tag;
      }
    };
  }, [locale]);
}
