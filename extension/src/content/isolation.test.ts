// The content script runs in every page: it must never hold or reach the token, and never call
// the network. These checks read its source (everything under src/content and what it imports).
import { describe, expect, it } from 'vitest';

const sources = import.meta.glob<string>(['./**/*.ts', '!./**/*.test.ts'], { query: '?raw', import: 'default', eager: true });

describe('content script isolation', () => {
  it('has sources to check', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(10);
  });

  it.each(Object.entries(sources))('%s uses no extension storage, no network and no page scripts', (_path, source) => {
    expect(source).not.toMatch(/chrome\.storage|\bfetch\s*\(|XMLHttpRequest|WebSocket|sendBeacon|EventSource/);
    expect(source).not.toMatch(/\beval\s*\(|new Function\s*\(|\.innerHTML\s*=|insertAdjacentHTML|document\.write/);
    expect(source).not.toMatch(/\btoken\b/i);
  });
});
