import type { Schemas } from '@/shared/api/client';

/**
 * Money is an integer amount in the currency's minor unit plus an ISO 4217 code (general rules §5;
 * the contract's `Money`). Never a float on the wire: people type major units (24 000 000 HUF,
 * 1 999.99 EUR) and this module converts, through the one formatter and the one input of the app.
 */
export type Money = Schemas['Money'];

/** Currencies offered first in pickers; any other ISO 4217 code is accepted too. */
export const commonCurrencies = ['EUR', 'HUF', 'USD', 'GBP', 'CHF', 'PLN', 'CZK', 'RON', 'SEK', 'DKK', 'NOK'] as const;

/** Every currency the browser knows (Intl), the common ones first. */
export function currencyCodes(): string[] {
  const all = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('currency') : [];
  const common: readonly string[] = commonCurrencies;
  return [...common, ...all.filter((c) => !common.includes(c))];
}

/** Whether a code looks like ISO 4217 (three capital letters); the backend checks the list. */
export function isCurrencyCode(code: string): boolean {
  return /^[A-Z]{3}$/.test(code);
}

// ISO 4217 minor units that are not 2. The stored amount must not depend on the browser: Intl's
// display digits differ between engines (some show HUF without fillér), so this table decides.
const isoMinorUnits: Readonly<Record<string, number>> = {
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
  CLF: 4,
  UYW: 4,
};

/** The digits of a currency's minor unit (ISO 4217): 2 for EUR and HUF, 0 for JPY, 3 for KWD. */
export function minorDigits(currency: string): number {
  return isoMinorUnits[currency] ?? 2;
}

/** Major units (as typed) to the integer minor amount, rounded half away from zero. */
export function toMinor(major: number, currency: string): number {
  // Rounding a fixed-point string first keeps 1.005 € at 101 cents (the float product is 100.4999…).
  const scaled = Number((Math.abs(major) * 10 ** minorDigits(currency)).toFixed(4));
  const minor = Math.round(scaled);
  return major < 0 ? -minor : minor;
}

/** The integer minor amount as major units (for the input). */
export function fromMinor(minor: number, currency: string): number {
  return minor / 10 ** minorDigits(currency);
}

/** Money in a locale's currency format ("24 000 000,00 Ft", "€1,999.99"). */
export function formatMoney(money: Money, locale: string): string {
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency: money.currency }).format(
      fromMinor(money.amount_minor, money.currency),
    );
  } catch {
    return `${String(money.amount_minor)} ${money.currency}`;
  }
}

/** The group and decimal separators of a locale's numbers (for the input). */
export function separators(locale: string): { group: string; decimal: string } {
  const parts = new Intl.NumberFormat(locale).formatToParts(1234567.5);
  return {
    group: parts.find((p) => p.type === 'group')?.value ?? ',',
    decimal: parts.find((p) => p.type === 'decimal')?.value ?? '.',
  };
}
