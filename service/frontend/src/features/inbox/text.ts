import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import type { InboxNotification } from './queries';

/** The notification types this build writes a text for; the backend only ever adds types. */
export const knownTypes = ['jobs.reminder.deadline', 'jobs.reminder.follow_up'] as const;

/**
 * Writes a notification's text from its stable type and parameters, in the interface language
 * (the backend never sends text to show). A type this build does not know gets a general text.
 */
export function useNotificationText(): (n: InboxNotification) => string {
  const { t } = useTranslation('inbox');
  const { locale } = useFormatters();
  return useMemo(() => {
    // A deadline is a calendar date: shown in UTC, so it never shifts a day.
    const dayFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' });
    const day = (d: string | undefined) => (d ? dayFormat.format(new Date(`${d}T00:00:00Z`)) : '');
    return (n: InboxNotification) => {
      const p = n.params;
      const title = p.title?.trim() ?? '';
      const company = p.company?.trim() ?? '';
      const named = title !== '' ? title : t('text.untitled');
      const listing = company !== '' ? t('text.listing', { title: named, company }) : named;
      const days = p.days ?? 0;
      switch (n.type) {
        case 'jobs.reminder.deadline':
          if (days <= 0) return t('text.deadline.today', { listing });
          if (days === 1) return t('text.deadline.tomorrow', { listing, date: day(p.deadline) });
          return t('text.deadline.soon', { listing, count: days, date: day(p.deadline) });
        case 'jobs.reminder.follow_up':
          return t('text.followUp', { listing, count: days });
        default:
          return t('text.unknown');
      }
    };
  }, [t, locale]);
}

/** A notification's link, when it is a path in this app (never another origin). */
export function localLink(link: string | null): string | null {
  if (!link?.startsWith('/') || link.startsWith('//') || link.startsWith('/\\')) return null;
  return link;
}
