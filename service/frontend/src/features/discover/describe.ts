import type { TFunction } from 'i18next';
import type { Schemas } from '@/shared/api/client';
import type { Formatters } from '@/shared/i18n/format';
import type { Listing } from './queries';

type RemoteScope = Schemas['DiscoverRemoteScope'];
type Salary = Schemas['DiscoverSalary'];
type T = TFunction<'discover'>;

const knownRegions = [
  'EU',
  'EEA',
  'EUROPE',
  'EMEA',
  'AMERICAS',
  'NORTH_AMERICA',
  'LATAM',
  'APAC',
  'UK_IRELAND',
  'DACH',
  'CEE',
  'NORDICS',
  'BALTICS',
  'BALKANS',
  'BENELUX',
  'WESTERN_EUROPE',
  'MIDDLE_EAST',
  'MENA',
  'AFRICA',
  'ASIA',
  'OCEANIA',
  'SCHENGEN',
] as const;
type KnownRegion = (typeof knownRegions)[number];
const isKnownRegion = (code: string): code is KnownRegion => (knownRegions as readonly string[]).includes(code);

function offset(minutes: number, f: Formatters): string {
  const sign = minutes < 0 ? '−' : '+';
  const abs = Math.abs(minutes);
  const hours = f.number(Math.floor(abs / 60));
  const rest = abs % 60;
  return `${sign}${hours}${rest === 0 ? '' : `:${String(rest).padStart(2, '0')}`}`;
}

export function scopeText(scope: RemoteScope, t: T, f: Formatters, fallback: string): string {
  const countries = scope.countries.map((c) => f.country(c));
  switch (scope.kind) {
    case 'worldwide':
      return t('scope.worldwide');
    case 'regions': {
      const regions = scope.regions.map((r) => (isKnownRegion(r) ? t(`region.${r}`) : r));
      return t('scope.from', { places: f.list([...regions, ...countries]) });
    }
    case 'countries':
      return t('scope.from', { places: f.list(countries) });
    case 'timezones':
      return scope.timezone === undefined
        ? t('scope.timezonesUnknown')
        : t('scope.timezones', {
            from: offset(scope.timezone.from_minutes, f),
            to: offset(scope.timezone.to_minutes, f),
          });
    case 'unknown':
      return scope.text !== undefined && scope.text !== '' ? scope.text : fallback;
  }
}

export function placeText(listing: Listing, t: T, f: Formatters): string {
  if (listing.cities.length > 0) {
    return f.list(
      listing.cities.map((c) =>
        c.country === undefined ? c.name : t('place.cityInCountry', { city: c.name, country: f.country(c.country) }),
      ),
    );
  }
  if (listing.countries.length > 0) return f.list(listing.countries.map((c) => f.country(c)));
  if (listing.location !== '') return listing.location;
  return t('place.unknown');
}

export function whereText(listing: Listing, t: T, f: Formatters): string {
  if (listing.work_mode === 'remote') {
    return scopeText(
      listing.remote_scope,
      t,
      f,
      listing.location !== '' ? listing.location : t('scope.unknown'),
    );
  }
  return placeText(listing, t, f);
}

export function salaryText(salary: Salary, t: T, f: Formatters): string {
  const { min, max, currency, period } = salary;
  let amount: string;
  if (min !== undefined && max !== undefined) amount = f.moneyRange(min, max, currency);
  else if (min !== undefined) amount = t('salary.from', { amount: f.money(min, currency) });
  else if (max !== undefined) amount = t('salary.upTo', { amount: f.money(max, currency) });
  else return '';
  return t(`salary.per.${period}`, { amount });
}
