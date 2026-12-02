import { afterEach, describe, expect, it, vi } from 'vitest';
import { apiError, json, noContent, stubApi } from '@/test/api';
import { api, call, onSessionEvent, postLogout, setLoginEnabled } from './client';
import { ApiError } from './errors';

afterEach(() => {
  setLoginEnabled(false);
});

describe('call()', () => {
  it('returns the data of a successful answer', async () => {
    stubApi({ 'GET /api/v1/info': () => json({ name: 'cvenhanced', version: '1.0.0' }) });
    await expect(call(api.GET('/api/v1/info'))).resolves.toMatchObject({ version: '1.0.0' });
  });

  it('throws the catalogue error with its status, name and trace id', async () => {
    stubApi({ 'GET /api/v1/me': () => apiError('LOGIN_REQUIRED', 1002, 401, 'trace-abc') });
    const error = await call(api.GET('/api/v1/me')).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({
      kind: 'api',
      httpStatus: 401,
      statusCode: 1002,
      statusName: 'LOGIN_REQUIRED',
      traceId: 'trace-abc',
    });
  });

  it('keeps the code but no name for a status name this build does not know', async () => {
    stubApi({ 'GET /api/v1/me': () => apiError('SOMETHING_NEWER', 3999, 409) });
    await expect(call(api.GET('/api/v1/me'))).rejects.toMatchObject({ kind: 'api', statusCode: 3999, statusName: null });
  });

  it('throws an http error for an answer without the error shape', async () => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('<html>Bad gateway</html>', { status: 502 })));
    await expect(call(api.GET('/api/v1/me'))).rejects.toMatchObject({ kind: 'http', httpStatus: 502, traceId: null });
  });

  it('throws a network error when there is no answer', async () => {
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')));
    await expect(call(api.GET('/api/v1/me'))).rejects.toMatchObject({ kind: 'network', httpStatus: null });
  });

  it('returns nothing for a 204 answer', async () => {
    stubApi({ 'DELETE /api/v1/tokens/:id': () => new Response(null, { status: 204 }) });
    await expect(
      call(api.DELETE('/api/v1/tokens/{id}', { params: { path: { id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41' } } })),
    ).resolves.toBeUndefined();
  });

  it('refreshes once on 401 and retries when login is enabled', async () => {
    setLoginEnabled(true);
    let meCalls = 0;
    let refreshCalls = 0;
    const events: string[] = [];
    const unsubscribe = onSessionEvent((e) => events.push(e));
    stubApi({
      'GET /api/v1/me': () => {
        meCalls += 1;
        return meCalls === 1 ? apiError('LOGIN_REQUIRED', 1002, 401) : json({ id: 'u1', auth_method: 'session' });
      },
      'POST /api/auth/refresh': () => {
        refreshCalls += 1;
        return noContent();
      },
    });

    try {
      await expect(call(api.GET('/api/v1/me'))).resolves.toMatchObject({ id: 'u1', auth_method: 'session' });
      expect(refreshCalls).toBe(1);
      expect(meCalls).toBe(2);
      expect(events).toEqual(['refreshed']);
    } finally {
      unsubscribe();
    }
  });

  it('deduplicates concurrent 401 refreshes into one request', async () => {
    setLoginEnabled(true);
    let refreshed = false;
    let refreshCalls = 0;
    stubApi({
      'GET /api/v1/me': () => (refreshed ? json({ id: 'u1' }) : apiError('LOGIN_REQUIRED', 1002, 401)),
      'GET /api/v1/tokens': () =>
        refreshed ? json({ items: [], next_cursor: null }) : apiError('LOGIN_REQUIRED', 1002, 401),
      'POST /api/auth/refresh': async () => {
        refreshCalls += 1;
        await Promise.resolve();
        refreshed = true;
        return noContent();
      },
    });

    const [me, tokens] = await Promise.all([call(api.GET('/api/v1/me')), call(api.GET('/api/v1/tokens'))]);
    expect(me).toMatchObject({ id: 'u1' });
    expect(tokens).toMatchObject({ items: [] });
    expect(refreshCalls).toBe(1);
  });

  it('emits ended when refresh returns 401 and preserves 503 without ending the session', async () => {
    setLoginEnabled(true);
    const events: string[] = [];
    const unsubscribe = onSessionEvent((e) => events.push(e));
    try {
      stubApi({
        'GET /api/v1/me': () => apiError('LOGIN_REQUIRED', 1002, 401),
        'POST /api/auth/refresh': () => apiError('SESSION_CHECK_UNAVAILABLE', 1006, 503),
      });
      await expect(call(api.GET('/api/v1/me'))).rejects.toMatchObject({
        httpStatus: 503,
        statusName: 'SESSION_CHECK_UNAVAILABLE',
      });
      expect(events).toEqual([]);

      stubApi({
        'GET /api/v1/me': () => apiError('LOGIN_REQUIRED', 1002, 401),
        'POST /api/auth/refresh': () => apiError('SESSION_ENDED', 1005, 401),
      });
      await expect(call(api.GET('/api/v1/me'))).rejects.toMatchObject({ httpStatus: 401 });
      expect(events).toEqual(['ended']);
    } finally {
      unsubscribe();
    }
  });

  it('posts logout and returns the provider logoutUrl', async () => {
    stubApi({
      'POST /api/auth/logout': () => json({ logoutUrl: 'https://idp.example/logout' }),
    });
    await expect(postLogout()).resolves.toEqual({ logoutUrl: 'https://idp.example/logout' });
  });
});
