import { afterEach, describe, expect, it, vi } from 'vitest';
import type { BarState } from '../shared/autofill';
import { showBar } from './bar';

afterEach(() => {
  document.documentElement.querySelectorAll('[data-cvenhanced]').forEach((el) => el.remove());
});

const state = (partial: Partial<BarState> = {}): BarState => ({
  runId: 'run-1',
  counts: { filled: 14, review: 3, sensitive: 2, missing: 1 },
  language: 'en',
  colorScheme: 'system',
  note: null,
  ...partial,
});

function shadow(): ShadowRoot {
  const host = document.querySelector('[data-cvenhanced="autofill-bar"]');
  if (host?.shadowRoot == null) throw new Error('no bar');
  return host.shadowRoot;
}

const button = (name: string) => [...shadow().querySelectorAll('button')].find((b) => b.textContent === name || b.getAttribute('aria-label') === name)!;

describe('the marks bar on the page', () => {
  it('says what the fill did, in its own shadow root, with a labelled region and keyboard-reachable buttons', () => {
    showBar(state(), vi.fn(), false);
    const region = shadow().querySelector('section')!;
    expect(shadow().getElementById(region.getAttribute('aria-labelledby')!)?.textContent).toBe('CVEnhanced autofill');
    expect(shadow().querySelector('.counts')?.textContent).toBe('Filled 14Review 3Left for you 2 (sensitive)Missing 1');
    expect([...shadow().querySelectorAll('button')].map((b) => b.getAttribute('aria-label') ?? b.textContent)).toEqual([
      'Close and remove the marks',
      'Next field to review',
      'Undo fill',
      'Save answers',
    ]);
    expect(shadow().textContent).toContain('CVEnhanced never sends it.');
  });

  it('speaks Hungarian and shows what the last action did', () => {
    const bar = showBar(state({ language: 'hu' }), vi.fn(), false);
    expect(shadow().querySelector('.counts')?.textContent).toContain('Rád hagyva 2 (érzékeny)');
    bar.update(state({ language: 'hu', note: { kind: 'saved', created: 2, updated: 1, unchanged: 0, dropped: 1 } }));
    expect(shadow().querySelector('[role="status"]')?.textContent).toBe('Válaszok mentve: 2 új, 1 frissítve, 0 változatlan. 1 kimaradt (érzékeny, a profilodból való vagy üres).');
  });

  it('passes its buttons and Escape to the worker, and ignores clicks a page script makes', () => {
    const onAction = vi.fn();
    showBar(state(), onAction, false);
    button('Next field to review').click();
    button('Save answers').click();
    button('Undo fill').click();
    shadow().querySelector('section')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(onAction.mock.calls.map((c) => c[0] as string)).toEqual(['next', 'save', 'undo', 'close']);

    document.documentElement.querySelectorAll('[data-cvenhanced]').forEach((el) => el.remove());
    const trusted = vi.fn();
    showBar(state(), trusted);
    button('Save answers').click();
    expect(trusted).not.toHaveBeenCalled();
  });

  it('goes away when removed', () => {
    showBar(state(), vi.fn(), false).remove();
    expect(document.querySelector('[data-cvenhanced="autofill-bar"]')).toBeNull();
  });

  it('follows the colour scheme setting: the page\'s scheme with System, else the one chosen', () => {
    const bar = showBar(state(), vi.fn(), false);
    const region = shadow().querySelector('section')!;
    expect(region.className).toBe('bar system');
    const css = [...shadow().adoptedStyleSheets].map((s) => [...s.cssRules].map((r) => r.cssText).join('\n')).join('\n') +
      [...shadow().querySelectorAll('style')].map((s) => s.textContent).join('\n');
    // Light colours for System (when the page prefers light) and for Light; the dark ones by default.
    expect(css).toMatch(/prefers-color-scheme: light/);
    expect(css).toContain('.bar.light');
    bar.update(state({ colorScheme: 'light' }));
    expect(region.className).toBe('bar light');
    bar.update(state({ colorScheme: 'dark' }));
    expect(region.className).toBe('bar dark');
  });
});
