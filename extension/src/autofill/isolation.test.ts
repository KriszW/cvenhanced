// The autofill script runs in web pages (every frame of a tab, on the owner's click): it must never
// hold or reach the token, never call the network, and never run page-supplied code. These checks
// read its sources (everything under src/autofill).
import { describe, expect, it } from 'vitest';

const sources = import.meta.glob<string>(['./**/*.ts', '!./**/*.test.ts', '!./**/*.test.tsx'], { query: '?raw', import: 'default', eager: true });

describe('autofill script isolation', () => {
  it('has sources to check', () => {
    expect(Object.keys(sources).length).toBeGreaterThanOrEqual(8);
  });

  it.each(Object.entries(sources))('%s uses no extension storage, no network and no page scripts', (_path, source) => {
    expect(source).not.toMatch(/chrome\.storage|\bfetch\s*\(|XMLHttpRequest|WebSocket|sendBeacon|EventSource/);
    expect(source).not.toMatch(/\beval\s*\(|new Function\s*\(|\.innerHTML\s*=|insertAdjacentHTML|document\.write/);
    expect(source).not.toMatch(/\btoken\b/i);
  });

  it('never submits a form itself', () => {
    for (const source of Object.values(sources)) expect(source).not.toMatch(/\.submit\s*\(|requestSubmit/);
  });
});
