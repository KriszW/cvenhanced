import { describe, expect, it, vi } from 'vitest';
import { createFormatters } from './format';
import { browserLocale, localeFromTag, ownerLocale } from './index';

describe('locale choice', () => {
  it('reads the language part of a tag', () => {
    expect(localeFromTag('hu-HU')).toBe('hu');
    expect(localeFromTag('EN_gb')).toBe('en');
    expect(localeFromTag('de-DE')).toBe('de');
    expect(localeFromTag('fr-FR')).toBeNull();
    expect(localeFromTag(null)).toBeNull();
  });

  it('takes the first browser language the app speaks, else English', () => {
    expect(browserLocale(['de-DE', 'hu-HU', 'en'])).toBe('de');
    expect(browserLocale(['fr-FR', 'hu-HU', 'en'])).toBe('hu');
    expect(browserLocale(['fr-FR'])).toBe('en');
    expect(browserLocale([])).toBe('en');
  });

  it('uses the owner’s saved language, and the browser’s while the owner saved none', () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['hu-HU']);
    expect(ownerLocale({ locale: 'en', locale_saved: false })).toBe('hu');
    expect(ownerLocale({ locale: 'en', locale_saved: true })).toBe('en');
    expect(ownerLocale({ locale: 'hu', locale_saved: true })).toBe('hu');
    expect(ownerLocale({ locale: 'de', locale_saved: true })).toBe('de');
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['de-DE']);
    expect(ownerLocale({ locale: 'hu', locale_saved: false })).toBe('de');
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['fr-FR']);
    expect(ownerLocale({ locale: 'hu', locale_saved: false })).toBe('en');
  });
});

describe('formatters', () => {
  it('format dates and numbers for the interface language through Intl', () => {
    const en = createFormatters('en', 'UTC');
    const hu = createFormatters('hu', 'UTC');
    const de = createFormatters('de', 'UTC');
    expect(en.dateTime('2026-11-28T09:15:00Z')).toBe(
      new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' }).format(
        new Date('2026-11-28T09:15:00Z'),
      ),
    );
    expect(en.dateTime('2026-11-28T09:15:00Z')).toContain('2026');
    expect(hu.dateTime('2026-11-28T09:15:00Z')).toMatch(/^2026\. nov/);
    expect(de.dateTime('2026-11-28T09:15:00Z')).toContain('28.');
    expect(en.number(1234567.5)).toBe('1,234,567.5');
    expect(hu.number(1234567.5)).toBe(new Intl.NumberFormat('hu').format(1234567.5));
    expect(de.number(1234567.5)).toBe(new Intl.NumberFormat('de').format(1234567.5));
    expect(en.country('HU')).toBe('Hungary');
    expect(de.language('de')).toBe('Deutsch');
  });
});
