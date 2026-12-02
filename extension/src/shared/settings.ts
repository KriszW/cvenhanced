// Settings shared by the service worker and the pages: the default backend, address rules and
// the UI language default.
import { LANGUAGES, type Language } from './messages';

/** The local stack (D-20). */
export const DEFAULT_BACKEND_URL = 'http://localhost:8480';

/**
 * The backend address as an origin ("http://host:port"), or null when it is not a plain
 * http(s) address. Paths, queries, fragments and credentials are refused: the API lives at the
 * origin's /api (one public origin, general rules §7).
 */
export function normaliseBackendUrl(input: string): string | null {
  let url: URL;
  try {
    url = new URL(input.trim());
  } catch {
    return null;
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return null;
  if (url.username !== '' || url.password !== '' || url.search !== '' || url.hash !== '') return null;
  if (url.pathname !== '/' && url.pathname !== '') return null;
  return url.origin;
}

/** The host permission pattern for a backend origin ("http://localhost:8480/*"). */
export function hostPermissionFor(origin: string): string {
  return `${origin}/*`;
}

/** en or hu from a browser language tag; anything else falls back to English. */
export function languageFromBrowser(tag: string | undefined): Language {
  const base = (tag ?? '').toLowerCase().split(/[-_]/)[0] ?? '';
  return (LANGUAGES as readonly string[]).includes(base) ? (base as Language) : 'en';
}
