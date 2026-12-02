import { useMemo } from 'react';
import { useFormatters } from '@/shared/i18n/format';

export interface ListingDates {
  /** A point in time (RFC 3339) as date and time. */
  dateTime: (iso: string) => string;
  /** A point in time as a date. */
  date: (iso: string) => string;
  /** A calendar date (YYYY-MM-DD), the same day in every time zone. */
  day: (date: string) => string;
}

/** Dates of listings through Intl, in the interface language. */
export function useListingDates(): ListingDates {
  const { locale, dateTime } = useFormatters();
  return useMemo(() => {
    const date = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' });
    const day = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' });
    return {
      dateTime,
      date: (iso) => date.format(new Date(iso)),
      day: (d) => day.format(new Date(`${d}T00:00:00Z`)),
    };
  }, [locale, dateTime]);
}

/** The address of a listing's page in this app. */
export function listingPath(id: string): string {
  return `/jobs?listing=${encodeURIComponent(id)}`;
}

/** The host name of an address, or null when it is none. */
export function hostOf(url: string | null | undefined): string | null {
  if (!url) return null;
  try {
    return new URL(url).hostname;
  } catch {
    return null;
  }
}

/** Today in the browser's time zone, as YYYY-MM-DD. */
export function today(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${String(now.getFullYear())}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/** "When it happened" as the API's time: empty or today is now; another day is its local noon. */
export function statusTime(day: string, now: Date = new Date()): string | undefined {
  if (day === '' || day === today(now)) return undefined;
  return new Date(`${day}T12:00:00`).toISOString();
}
