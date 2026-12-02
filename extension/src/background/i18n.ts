// Texts the service worker shows itself (notifications), from the same message files as the
// pages, in the language the user chose in the options (else the browser's).
import en from '../shared/i18n/locales/en.json';
import hu from '../shared/i18n/locales/hu.json';
import type { Language } from '../shared/messages';
import { languageFromBrowser } from '../shared/settings';
import { readConfig } from './storage';

type Notifications = typeof en.notifications;
export type WorkerTextKey = `notifications.${keyof Notifications}`;

const files: Record<Language, { notifications: Notifications }> = { en, hu };

export function textFor(language: Language): (key: WorkerTextKey, values?: Record<string, string>) => string {
  return (key, values = {}) => {
    const name = key.slice('notifications.'.length) as keyof Notifications;
    const template = files[language].notifications[name];
    return template.replace(/\{\{(\w+)\}\}/g, (match, variable: string) => values[variable] ?? match);
  };
}

export async function workerText(): Promise<ReturnType<typeof textFor>> {
  const config = await readConfig();
  return textFor(config.language ?? languageFromBrowser(chrome.i18n.getUILanguage()));
}
