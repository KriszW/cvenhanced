import { describe, expect, it } from 'vitest';
import { isOwnOrigin } from './vite.proxy.ts';

describe('isOwnOrigin', () => {
  it('accepts the dev server’s own origin', () => {
    expect(isOwnOrigin({ origin: 'http://localhost:5173', host: 'localhost:5173' })).toBe(true);
    expect(isOwnOrigin({ origin: 'HTTP://LocalHost:5173', host: 'localhost:5173' })).toBe(true);
  });

  it('refuses a foreign or missing origin', () => {
    expect(isOwnOrigin({ origin: 'https://example.test', host: 'localhost:5173' })).toBe(false);
    expect(isOwnOrigin({ origin: 'null', host: 'localhost:5173' })).toBe(false);
    expect(isOwnOrigin({ host: 'localhost:5173' })).toBe(false);
    expect(isOwnOrigin({ origin: 'http://localhost:5173' })).toBe(false);
  });
});
