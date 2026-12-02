import { notifications } from '@mantine/notifications';
import { i18next } from '../i18n';

export interface NotifyOptions {
  message: string;
  color?: 'brand' | 'red';
}

/** Shows a short confirmation; its close button is named in the interface language. */
export function notify({ message, color = 'brand' }: NotifyOptions): void {
  notifications.show({
    message,
    color,
    closeButtonProps: { 'aria-label': i18next.t('actions.close') },
  });
}
