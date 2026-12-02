import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { localeFromTag, fallbackLocale, type Locale } from './index';

type AnyFormat =
  | Intl.NumberFormat
  | Intl.DateTimeFormat
  | Intl.RelativeTimeFormat
  | Intl.DisplayNames
  | Intl.ListFormat;

const cache = new Map<string, AnyFormat>();

function cached<T extends AnyFormat>(key: string, make: () => T): T {
  let format = cache.get(key) as T | undefined;
  if (format === undefined) {
    format = make();
    cache.set(key, format);
  }
  return format;
}

const exponents: Readonly<Record<string, number>> = {
  BIF: 0,
  CLP: 0,
  DJF: 0,
  GNF: 0,
  ISK: 0,
  JPY: 0,
  KMF: 0,
  KRW: 0,
  PYG: 0,
  RWF: 0,
  UGX: 0,
  UYI: 0,
  VND: 0,
  VUV: 0,
  XAF: 0,
  XOF: 0,
  XPF: 0,
  BHD: 3,
  IQD: 3,
  JOD: 3,
  KWD: 3,
  LYD: 3,
  OMR: 3,
  TND: 3,
};

export function minorDigits(currency: string): number {
  return exponents[currency] ?? 2;
}

function moneyFormat(locale: string, currency: string): Intl.NumberFormat {
  return cached(
    `money|${locale}|${currency}`,
    () =>
      new Intl.NumberFormat(locale, {
        style: 'currency',
        currency,
        minimumFractionDigits: 0,
        maximumFractionDigits: minorDigits(currency),
      }),
  );
}

const toUnits = (minor: number, currency: string) => minor / 10 ** minorDigits(currency);

export function formatMoney(minor: number, currency: string, locale: string): string {
  return moneyFormat(locale, currency).format(toUnits(minor, currency));
}

export function formatMoneyRange(min: number, max: number, currency: string, locale: string): string {
  if (min === max) return formatMoney(min, currency, locale);
  return moneyFormat(locale, currency).formatRange(toUnits(min, currency), toUnits(max, currency));
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export function formatRelative(iso: string, now: number, locale: string): string {
  const format = cached(`relative|${locale}`, () => new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }));
  const diff = new Date(iso).getTime() - now;
  const size = Math.abs(diff);
  if (size < MINUTE) return format.format(0, 'second');
  if (size < HOUR) return format.format(Math.round(diff / MINUTE), 'minute');
  if (size < DAY) return format.format(Math.round(diff / HOUR), 'hour');
  return format.format(Math.round(diff / DAY), 'day');
}

export function formatCountry(code: string, locale: string): string {
  try {
    return (
      cached(`country|${locale}`, () => new Intl.DisplayNames(locale, { type: 'region', fallback: 'code' })).of(code) ??
      code
    );
  } catch {
    return code;
  }
}

export function formatLanguage(code: string, locale: string): string {
  try {
    return (
      cached(`language|${locale}`, () => new Intl.DisplayNames(locale, { type: 'language', fallback: 'code' })).of(
        code,
      ) ?? code
    );
  } catch {
    return code;
  }
}

export function formatDuration(ms: number, locale: string): string {
  const minutes = ms >= MINUTE;
  return cached(
    `duration|${locale}|${String(minutes)}`,
    () =>
      new Intl.NumberFormat(locale, {
        style: 'unit',
        unit: minutes ? 'minute' : 'second',
        unitDisplay: 'short',
        maximumFractionDigits: 1,
      }),
  ).format(minutes ? ms / MINUTE : ms / 1000);
}

export function formatList(items: readonly string[], locale: string): string {
  return cached(`list|${locale}`, () => new Intl.ListFormat(locale, { style: 'short', type: 'unit' })).format(items);
}

/** The IANA time zones the browser knows, sorted, with `include` (a stored one) always among them. */
export function timeZones(...include: string[]): string[] {
  const known = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  return [...new Set([...known, ...include.filter((z) => z !== '')])].sort((a, b) => a.localeCompare(b));
}

export interface Formatters {
  locale: Locale;
  /** A point in time (RFC 3339) as date and time in the interface language and the browser's zone. */
  dateTime: (iso: string) => string;
  number: (value: number) => string;
  money: (minor: number, currency: string) => string;
  moneyRange: (min: number, max: number, currency: string) => string;
  relative: (iso: string, now: number) => string;
  country: (code: string) => string;
  language: (code: string) => string;
  list: (items: readonly string[]) => string;
  duration: (ms: number) => string;
}

export function createFormatters(locale: Locale, timeZone?: string): Formatters {
  const dateTime = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone });
  const number = new Intl.NumberFormat(locale);
  return {
    locale,
    dateTime: (iso) => dateTime.format(new Date(iso)),
    number: (value) => number.format(value),
    money: (minor, currency) => formatMoney(minor, currency, locale),
    moneyRange: (min, max, currency) => formatMoneyRange(min, max, currency, locale),
    relative: (iso, now) => formatRelative(iso, now, locale),
    country: (code) => formatCountry(code, locale),
    language: (code) => formatLanguage(code, locale),
    list: (items) => formatList(items, locale),
    duration: (ms) => formatDuration(ms, locale),
  };
}

/** Dates, numbers, money, places and durations for the current interface language through Intl. */
export function useFormatters(): Formatters {
  const { i18n } = useTranslation();
  const locale = localeFromTag(i18n.resolvedLanguage ?? i18n.language) ?? fallbackLocale;
  return useMemo(() => createFormatters(locale), [locale]);
}

/** The current time, renewed every `everyMs` (default a minute), so relative times stay up to date. */
export function useNow(everyMs = MINUTE): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => {
      setNow(Date.now());
    }, everyMs);
    return () => {
      clearInterval(timer);
    };
  }, [everyMs]);
  return now;
}
