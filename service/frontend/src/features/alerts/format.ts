import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import type { InboxItem, SendResult } from './queries';

const sendResults: readonly SendResult[] = [
  'ok',
  'not_configured',
  'webhook_invalid',
  'rate_limited',
  'network',
  'timeout',
  'discord_unavailable',
  'invalid_payload',
  'webhook_unauthorized',
  'webhook_not_found',
  'discord_rejected',
];

function isSendResult(code: string): code is SendResult {
  return (sendResults as readonly string[]).includes(code);
}

export function useResultText(): (code: string) => string {
  const { t } = useTranslation('alerts');
  return (code) => (isSendResult(code) ? t(`result.${code}`) : t('result.unknown', { code }));
}

export function usePlaceText(): (listing: InboxItem['listing']) => string {
  const { t } = useTranslation('alerts');
  const f = useFormatters();
  return (l) => {
    if (l.work_mode === 'remote') {
      const s = l.remote_scope;
      const named = [...s.regions, ...s.countries.map((c) => f.country(c))];
      const scope =
        s.text !== undefined && s.text !== ''
          ? s.text
          : s.kind === 'worldwide'
            ? t('inbox.anywhere')
            : named.length > 0
              ? f.list(named)
              : t('inbox.notStated');
      return t('inbox.remoteFrom', { scope });
    }
    const cities = l.cities.map((c) =>
      c.country === undefined ? c.name : t('inbox.cityInCountry', { city: c.name, country: f.country(c.country) }),
    );
    const places = f.list(cities.length > 0 ? cities : l.countries.map((c) => f.country(c)));
    if (places === '') return t('inbox.notStated');
    if (l.location_unclear) return t('inbox.locationUnclear', { places });
    if (l.area !== undefined && l.area !== '') return t('inbox.nearArea', { places, area: l.area });
    return places;
  };
}
