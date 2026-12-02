import type { TFunction } from 'i18next';
import type { Run } from './queries';

type T = TFunction<'sources'>;

const knownCodes = [
  'http_403',
  'http_404',
  'http_429',
  'http_999',
  'timeout',
  'network',
  'cancelled',
  'internal',
  'parse',
  'bad_url',
  'too_large',
  'robots_disallowed',
  'robots_unavailable',
  'no_browser',
  'browser_unavailable',
  'browser_invalid',
  'browser_failed',
  'browser_blocked',
  'login_wall',
  'challenge',
  'captcha',
  'block_page',
  'abandoned',
] as const;
type KnownCode = (typeof knownCodes)[number];
const isKnownCode = (code: string): code is KnownCode => (knownCodes as readonly string[]).includes(code);

export function errorCodeText(code: string, t: T): string {
  if (isKnownCode(code)) return t(`errorCode.${code}`);
  const http = /^http_(\d{3})$/.exec(code);
  if (http?.[1] !== undefined) return t('errorCodeHttp', { status: http[1] });
  return t('errorCodeUnknown', { code });
}

export function everyText(minutes: number, t: T): string {
  if (minutes >= 60 && minutes % 60 === 0) return t('every.hours', { count: minutes / 60 });
  return t('every.minutes', { count: minutes });
}

export function outcomeColor(outcome: Run['outcome']): string {
  switch (outcome) {
    case 'ok':
      return 'brand';
    case 'partial':
      return 'accent';
    case 'failed':
      return 'red';
    case 'blocked':
      return 'accent';
    case undefined:
      return 'blue';
  }
}
