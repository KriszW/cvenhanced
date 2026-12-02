import { vi } from 'vitest';

export interface StubCall {
  method: string;
  path: string;
  query: URLSearchParams;
  body: unknown;
}

type Reply = Response | Promise<Response>;
type Handler = (call: StubCall) => Reply;

export function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

export function noContent(): Response {
  return new Response(null, { status: 204 });
}

export function apiError(statusName: string, statusCode: number, httpStatus: number, traceId = 'trace-0123456789'): Response {
  return json({ status_code: statusCode, status_name: statusName, trace_id: traceId, message: statusName }, httpStatus);
}

/**
 * Replaces the global fetch with a table of routes, keyed "METHOD /path" (":name" matches one
 * path segment). Unknown routes answer the catalogue's NOT_FOUND. Returns the calls made.
 */
export function stubApi(routes: Record<string, Handler>): StubCall[] {
  const calls: StubCall[] = [];
  const table = Object.entries(routes).map(([key, handler]) => {
    const [method = 'GET', pattern = '/'] = key.split(' ');
    const regex = new RegExp(`^${pattern.replace(/:[a-z]+/gi, '[^/]+')}$`);
    return { method, regex, handler };
  });
  vi.stubGlobal('fetch', async (input: Request) => {
    const url = new URL(input.url);
    const text = await input.text();
    const call: StubCall = {
      method: input.method,
      path: url.pathname,
      query: url.searchParams,
      body: text ? (JSON.parse(text) as unknown) : undefined,
    };
    calls.push(call);
    const route = table.find((r) => r.method === call.method && r.regex.test(call.path));
    return route ? route.handler(call) : apiError('NOT_FOUND', 1404, 404);
  });
  return calls;
}

export const owner = {
  id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41',
  display_name: 'Alex Example',
  locale: 'en' as const,
  auth_method: 'owner_mode' as const,
  locale_saved: true,
};

export function token(n: number, overrides: Partial<Record<string, unknown>> = {}) {
  return {
    id: `0193b3a4-6f3e-7c2a-9d1e-${String(n).padStart(12, '0')}`,
    name: `Token ${n}`,
    display_prefix: `Ab${String(n).padStart(6, '0')}`,
    created_at: '2026-11-28T09:15:00Z',
    last_used_at: null,
    revoked_at: null,
    ...overrides,
  };
}
