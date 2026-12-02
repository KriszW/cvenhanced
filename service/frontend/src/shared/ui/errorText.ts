import { useTranslation } from 'react-i18next';
import { isApiError } from '../api/errors';

/** The localised text for any error a page can get: from its status_name when it has one. */
export function useErrorText(error: unknown): string {
  const { t } = useTranslation('errors');
  if (!isApiError(error)) return t('client.UNEXPECTED');
  switch (error.kind) {
    case 'network':
      return t('client.NETWORK');
    case 'http':
      return error.httpStatus ? t('client.HTTP', { status: error.httpStatus }) : t('client.UNKNOWN');
    case 'api':
      return error.statusName ? t(`status.${error.statusName}`) : t('client.UNKNOWN');
  }
}
