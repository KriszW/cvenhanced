// Renders a page component the way boot() does: Mantine theme + i18next in a chosen language.
import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { initI18n } from '../src/shared/i18n';
import { ExtensionError, type Language } from '../src/shared/messages';
import { AppProviders } from '../src/shared/ui/app';

export async function renderPage(ui: ReactNode, language: Language = 'en') {
  const instance = await initI18n(language);
  return render(<AppProviders instance={instance}>{ui}</AppProviders>);
}

type Handler = (payload: never) => unknown;

/**
 * Answers worker requests from a table: { 'listing/get': (payload) => data | Error }. An Error
 * fails with its message as the code; an ExtensionError with its code and status name.
 */
export function workerReplies(table: Record<string, Handler>) {
  return async (message: unknown): Promise<unknown> => {
    const { type, payload } = message as { type: string; payload: never };
    const handler = table[type];
    if (handler === undefined) return { ok: false, error: { code: 'invalid_message' } };
    const result = await handler(payload);
    if (result instanceof ExtensionError) {
      return { ok: false, error: result.statusName === undefined ? { code: result.code } : { code: result.code, statusName: result.statusName } };
    }
    if (result instanceof Error) return { ok: false, error: { code: result.message } };
    return { ok: true, data: result };
  };
}
