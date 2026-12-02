// The backend calls. Only the service worker makes them (D-26), with the bearer token, to the
// configured origin, and only after the user granted the host permission for it.
import createClient from 'openapi-fetch';
import { ExtensionError, type ConnectionStatus } from '../shared/messages';
import { hostPermissionFor } from '../shared/settings';
import type { paths } from '../shared/api/schema.gen';
import { readConfig } from './storage';

const TIMEOUT_MS = 10_000;

export function apiClient(backendUrl: string, token: string) {
  return createClient<paths>({
    baseUrl: backendUrl,
    headers: { Authorization: `Bearer ${token}` },
    credentials: 'omit',
    // Looked up per call, so tests can replace fetch.
    fetch: (request: Request) => globalThis.fetch(request),
  });
}

export type ApiClient = ReturnType<typeof apiClient>;

export async function hasHostPermission(backendUrl: string): Promise<boolean> {
  try {
    return await chrome.permissions.contains({ origins: [hostPermissionFor(backendUrl)] });
  } catch {
    return false;
  }
}

/**
 * The catalogue status name of an error answer, or `HTTP_<status>` when the answer is not the
 * API's error shape (a proxy in between may answer with something else).
 */
export function statusNameOf(response: Response, body: unknown): string {
  const name = typeof body === 'object' && body !== null && 'status_name' in body ? body.status_name : undefined;
  return typeof name === 'string' && /^[A-Z][A-Z0-9_]*$/.test(name) ? name : `HTTP_${String(response.status)}`;
}

/** Any failure of a backend call as the extension's error: no answer is `network`. */
export function toExtensionError(error: unknown): ExtensionError {
  if (error instanceof ExtensionError) return error;
  if (error instanceof TypeError) return new ExtensionError('network');
  if (error instanceof DOMException && (error.name === 'AbortError' || error.name === 'TimeoutError')) return new ExtensionError('network');
  return new ExtensionError('internal');
}

interface ApiResult<T> {
  data?: T;
  error?: unknown;
  response: Response;
}

/** Runs one call: its data on success, else ExtensionError (`api` with the status name, or `network`). */
export async function send<T>(request: () => Promise<ApiResult<T>>): Promise<T> {
  let result: ApiResult<T>;
  try {
    result = await request();
  } catch (error) {
    throw toExtensionError(error);
  }
  if (!result.response.ok) throw new ExtensionError('api', statusNameOf(result.response, result.error));
  if (result.data === undefined) throw new ExtensionError('internal');
  return result.data;
}

/** Like send(), for answers without a body (204). */
export async function sendNoContent(request: () => Promise<ApiResult<unknown>>): Promise<void> {
  let result: ApiResult<unknown>;
  try {
    result = await request();
  } catch (error) {
    throw toExtensionError(error);
  }
  if (!result.response.ok) throw new ExtensionError('api', statusNameOf(result.response, result.error));
}

export interface Backend {
  client: ApiClient;
  backendUrl: string;
}

/** The client for the configured backend; `not_paired` without a token, `permission_missing` without access. */
export async function requireBackend(): Promise<Backend> {
  const config = await readConfig();
  if (config.token === undefined) throw new ExtensionError('not_paired');
  if (!(await hasHostPermission(config.backendUrl))) throw new ExtensionError('permission_missing');
  return { client: apiClient(config.backendUrl, config.token), backendUrl: config.backendUrl };
}

/** GET /api/v1/me with the token: who the extension acts for. */
export async function checkConnection(backendUrl: string, token: string): Promise<ConnectionStatus> {
  if (!(await hasHostPermission(backendUrl))) {
    return { state: 'failed', backendUrl, error: 'permission_missing' };
  }
  try {
    const { data, error, response } = await apiClient(backendUrl, token).GET('/api/v1/me', {
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    if (data !== undefined) {
      return { state: 'connected', backendUrl, displayName: data.display_name, authMethod: data.auth_method };
    }
    return { state: 'failed', backendUrl, error: 'api', statusName: statusNameOf(response, error) };
  } catch {
    return { state: 'failed', backendUrl, error: 'network' };
  }
}
