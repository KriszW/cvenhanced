// The marks bar: a small panel at the bottom of the page after a fill, in its own shadow root so
// the page's styles cannot reach it (nor its styles the page). It says what the fill did ("Filled
// 14 · Review 3 · Left for you 2 (sensitive) · Missing 1") and offers "Next field to review",
// "Undo fill", "Save answers" and a close button. Every text comes from the message files; every
// colour from the theme, dark or light as the owner's colour scheme setting (or, with "System",
// the browser's) says. Built with DOM calls only (no markup strings).
import type { BarAction, BarNote, BarState } from '../shared/autofill';
import { autofillBar as en } from '../shared/i18n/locales/en.json';
import { autofillBar as hu } from '../shared/i18n/locales/hu.json';
import { fillMarks, overlay, overlayLight } from '../theme';

type Texts = typeof en;
const TEXTS: Record<'en' | 'hu', Texts> = { en, hu };

function format(template: string, values: Record<string, number>): string {
  return template.replace(/\{\{(\w+)\}\}/g, (match, name: string) => (values[name] === undefined ? match : String(values[name])));
}

/** The bar's colours as CSS variables: dark by default, light when the owner or the page's scheme says so. */
function colours(p: Record<keyof typeof overlay, string>): string {
  return `--cve-bg: ${p.background}; --cve-surface: ${p.surface}; --cve-border: ${p.border}; --cve-text: ${p.text};
  --cve-strong: ${p.strongText}; --cve-focus: ${p.focus}; --cve-button-bg: ${p.buttonBackground}; --cve-button-text: ${p.buttonText};
  --cve-shadow: ${p.shadow};`;
}

const CSS = `
:host { all: initial; }
.bar {
  ${colours(overlay)}
  position: fixed; right: 16px; bottom: 16px; z-index: 2147483647; box-sizing: border-box;
  max-width: min(440px, calc(100vw - 32px)); padding: 12px 14px; border-radius: 12px;
  background: var(--cve-bg); color: var(--cve-text); border: 1px solid var(--cve-border);
  box-shadow: 0 8px 28px var(--cve-shadow);
  font: 14px/1.4 system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
}
.bar.light { ${colours(overlayLight)} }
@media (prefers-color-scheme: light) { .bar.system { ${colours(overlayLight)} } }
.head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.title { margin: 0; font-size: 14px; font-weight: 650; color: var(--cve-strong); }
.counts { display: flex; flex-wrap: wrap; gap: 4px 12px; margin: 8px 0 0; padding: 0; list-style: none; }
.count { display: inline-flex; align-items: center; gap: 6px; }
.swatch { display: inline-block; width: 12px; height: 12px; border-radius: 3px; box-sizing: border-box; }
.swatch.filled { background: ${fillMarks.filled}; }
.swatch.review { background: ${fillMarks.review}; }
.swatch.sensitive { border: 2px dashed ${fillMarks.sensitive}; }
.swatch.missing { background: ${fillMarks.missing}; }
.note, .hint { margin: 8px 0 0; font-size: 13px; }
.hint { color: var(--cve-text); }
.actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
button {
  font: inherit; font-size: 13px; cursor: pointer; border-radius: 8px; padding: 6px 10px;
  border: 1px solid var(--cve-border); background: var(--cve-surface); color: var(--cve-strong);
}
button.primary { background: var(--cve-button-bg); color: var(--cve-button-text); border-color: var(--cve-button-bg); }
button.close { padding: 2px 8px; font-size: 16px; line-height: 1.2; }
button:focus-visible { outline: 3px solid var(--cve-focus); outline-offset: 2px; }
@media (prefers-reduced-motion: no-preference) { .bar { transition: opacity 120ms ease-out; } }
`;

export interface Bar {
  update(state: BarState): void;
  remove(): void;
}

function sheetFor(root: ShadowRoot): void {
  try {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(CSS);
    root.adoptedStyleSheets = [sheet];
  } catch {
    const style = document.createElement('style');
    style.textContent = CSS;
    root.append(style);
  }
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, className: string, text = ''): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className !== '') node.className = className;
  if (text !== '') node.textContent = text;
  return node;
}

function noteText(t: Texts, note: BarNote | null): string {
  if (note === null) return '';
  switch (note.kind) {
    case 'saved': {
      const saved = format(t.saved, { created: note.created, updated: note.updated, unchanged: note.unchanged });
      return note.dropped > 0 ? `${saved} ${format(t.savedDropped, { dropped: note.dropped })}` : saved;
    }
    case 'nothingToSave':
      return t.nothingToSave;
    case 'saveFailed':
      return t.saveFailed;
    case 'noneLeft':
      return t.noneLeft;
  }
}

/**
 * Shows the bar (one per frame) and calls `onAction` for its buttons. Only a person's clicks and
 * keys count (`isTrusted`): a page script cannot press "Save answers" for the owner.
 */
export function showBar(state: BarState, onAction: (action: BarAction) => void, requireTrusted = true): Bar {
  const host = document.createElement('div');
  host.setAttribute('data-cvenhanced', 'autofill-bar');
  // Open, so accessibility tools and browser tests can read it; the page's styles still cannot reach in.
  const root = host.attachShadow({ mode: 'open' });
  sheetFor(root);

  const bar = el('section', 'bar');
  const head = el('div', 'head');
  const title = el('h2', 'title');
  title.id = 'cve-bar-title';
  const close = el('button', 'close', '×');
  close.type = 'button';
  head.append(title, close);
  const counts = el('ul', 'counts');
  counts.setAttribute('aria-live', 'polite');
  const note = el('p', 'note');
  note.setAttribute('role', 'status');
  const hint = el('p', 'hint');
  const actions = el('div', 'actions');
  const next = el('button', 'primary');
  const undo = el('button', '');
  const save = el('button', '');
  for (const button of [next, undo, save]) button.type = 'button';
  actions.append(next, undo, save);
  bar.append(head, counts, note, hint, actions);
  bar.setAttribute('aria-labelledby', title.id);
  root.append(bar);

  let current = state;
  const render = (): void => {
    const t = TEXTS[current.language];
    // `system` follows the page's prefers-color-scheme (the CSS above); `light` and `dark` are fixed.
    bar.className = `bar ${current.colorScheme}`;
    title.textContent = t.title;
    close.setAttribute('aria-label', t.close);
    close.title = t.close;
    next.textContent = t.next;
    undo.textContent = t.undo;
    save.textContent = t.save;
    hint.textContent = t.hint;
    const items: [string, string][] = [
      ['filled', format(t.filled, { count: current.counts.filled })],
      ['review', format(t.review, { count: current.counts.review })],
      ['sensitive', format(t.sensitive, { count: current.counts.sensitive })],
      ['missing', format(t.missing, { count: current.counts.missing })],
    ];
    counts.replaceChildren(
      ...items.map(([kind, text]) => {
        const item = el('li', 'count');
        const swatch = el('span', `swatch ${kind}`);
        swatch.setAttribute('aria-hidden', 'true');
        item.append(swatch, el('span', '', text));
        return item;
      }),
    );
    const message = noteText(t, current.note);
    note.textContent = message;
    note.hidden = message === '';
  };
  render();

  const on = (button: HTMLButtonElement, action: BarAction): void => {
    button.addEventListener('click', (event) => {
      if (requireTrusted && !event.isTrusted) return;
      onAction(action);
    });
  };
  on(next, 'next');
  on(undo, 'undo');
  on(save, 'save');
  on(close, 'close');
  bar.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && (!requireTrusted || event.isTrusted)) {
      event.stopPropagation();
      onAction('close');
    }
  });

  document.documentElement.append(host);
  return {
    update(nextState: BarState) {
      current = nextState;
      render();
    },
    remove() {
      host.remove();
    },
  };
}
