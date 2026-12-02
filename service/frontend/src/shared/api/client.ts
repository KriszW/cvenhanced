import createClient from 'openapi-fetch';
import { ApiError } from './errors';
import type { components, paths } from './schema.gen';

/** The contract's schemas, e.g. `Schemas['Me']`. */
export type Schemas = components['schemas'];

/** Session lifecycle notification emitted after a 401 refresh attempt. */
export type SessionEvent = 'refreshed' | 'ended';

const sessionListeners = new Set<(event: SessionEvent) => void>();

/** Subscribes auth state to refresh outcomes; returns an unsubscribe function. */
export function onSessionEvent(listener: (event: SessionEvent) => void): () => void {
  sessionListeners.add(listener);
  return () => {
    sessionListeners.delete(listener);
  };
}

function emitSessionEvent(event: SessionEvent): void {
  for (const listener of sessionListeners) listener(event);
}

let loginActive = false;

/** Enables or disables transparent 401 session refresh (follows GET /api/v1/info login_enabled). */
export function setLoginEnabled(enabled: boolean): void {
  loginActive = enabled;
}

type RefreshOutcome =
  | { kind: 'refreshed' }
  | { kind: 'ended' }
  | { kind: 'failed'; response?: Response; cause?: unknown };

let inflightRefresh: Promise<RefreshOutcome> | null = null;

/** Runs one shared POST /api/auth/refresh; concurrent 401s await the same in-flight promise. */
export function refreshSession(): Promise<RefreshOutcome> {
  inflightRefresh ??= (async (): Promise<RefreshOutcome> => {
    try {
      const req = new Request(new URL('/api/auth/refresh', window.location.origin), {
        method: 'POST',
        credentials: 'same-origin',
      });
      const response = await globalThis.fetch(req);
      if (response.ok) return { kind: 'refreshed' };
      if (response.status === 401 || response.status === 404) return { kind: 'ended' };
      return { kind: 'failed', response };
    } catch (cause) {
      return { kind: 'failed', cause };
    }
  })().then((outcome) => {
    inflightRefresh = null;
    if (outcome.kind === 'refreshed' || outcome.kind === 'ended') emitSessionEvent(outcome.kind);
    return outcome;
  });
  return inflightRefresh;
}

/** Signs out via POST /api/auth/logout and returns the optional provider end-session URL. */
export async function postLogout(): Promise<{ logoutUrl: string }> {
  let response: Response;
  try {
    const req = new Request(new URL('/api/auth/logout', window.location.origin), {
      method: 'POST',
      credentials: 'same-origin',
    });
    response = await globalThis.fetch(req);
  } catch (cause) {
    throw ApiError.network(cause);
  }
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    body = undefined;
  }
  if (!response.ok) throw ApiError.fromResponse(response.status, body);
  const logoutUrl =
    typeof body === 'object' && body !== null && 'logoutUrl' in body && typeof body.logoutUrl === 'string'
      ? body.logoutUrl
      : '';
  return { logoutUrl };
}

/**
 * Fetch wrapper for the generated API client. Late-bound to globalThis.fetch so tests can stub it.
 * When OIDC sign-in is active (`setLoginEnabled(true)`), an HTTP 401 triggers one shared
 * `POST /api/auth/refresh` attempt and retries the request once on success.
 */
async function authFetch(request: Request): Promise<Response> {
  if (!loginActive) return globalThis.fetch(request);
  const retryCopy = request.clone();
  const first = await globalThis.fetch(request);
  if (first.status !== 401) return first;

  const outcome = await refreshSession();
  if (outcome.kind === 'ended') return first;
  if (outcome.kind === 'failed') {
    if (outcome.response) return outcome.response;
    throw outcome.cause;
  }

  const second = await globalThis.fetch(retryCopy);
  if (second.status === 401) emitSessionEvent('ended');
  return second;
}

/**
 * The typed API client. Same origin (D-19): carries session cookies when OIDC sign-in is enabled;
 * in local-owner mode the backend treats its requests as the owner's. Call it only from a feature's
 * queries.ts (reads) or mutations.ts (writes), always through call().
 */
export const api = createClient<paths>({
  baseUrl: window.location.origin,
  credentials: 'same-origin',
  fetch: authFetch,
});

interface Result<T> {
  data?: T;
  error?: unknown;
  response: Response;
}

/**
 * Awaits an api call and returns its data, or throws one ApiError: the catalogue's error for an
 * error answer, `http` for an error answer of another shape, `network` when there was no answer.
 */
export async function call<T>(request: Promise<Result<T>>): Promise<T> {
  let result: Result<T>;
  try {
    result = await request;
  } catch (cause) {
    throw ApiError.network(cause);
  }
  if (!result.response.ok) throw ApiError.fromResponse(result.response.status, result.error);
  return result.data as T;
}
