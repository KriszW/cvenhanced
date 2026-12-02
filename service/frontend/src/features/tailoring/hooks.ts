import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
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

/** The text for a catalogue status name stored on a failed run (errors namespace), if known. */
export function useErrorCodeText(): (code: string | undefined) => string {
  const { t, i18n } = useTranslation('errors');
  return (code) => {
    const key = `status.${code ?? ''}`;
    return code && i18n.exists(`errors:${key}`) ? t(key as 'status.INTERNAL') : t('client.UNKNOWN');
  };
}

/** Dates of tailorings through Intl, in the interface language. */
export function useDate(): (iso: string) => string {
  const { locale } = useFormatters();
  return useMemo(() => {
    const f = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' });
    return (iso: string) => f.format(new Date(iso));
  }, [locale]);
}
