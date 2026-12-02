// The marks around the fields a fill touched: an outline in the theme's colours (green from the
// profile or the CV, amber to check, grey dashed left for you, red required and empty). Set
// through the element's style object (CSSOM, which a page's Content-Security-Policy allows), with
// the page's own outline kept and put back when the marks go. The page's attributes and classes
// are never changed.
import type { FieldState } from '../shared/autofill';
import { fillMarks } from '../theme';

type Marked = 'filled' | 'review' | 'sensitive' | 'missing';

const STYLE: Record<Marked, { outline: string }> = {
  filled: { outline: `2px solid ${fillMarks.filled}` },
  review: { outline: `3px solid ${fillMarks.review}` },
  sensitive: { outline: `2px dashed ${fillMarks.sensitive}` },
  missing: { outline: `3px solid ${fillMarks.missing}` },
};

interface Saved {
  outline: string;
  outlinePriority: string;
  offset: string;
  offsetPriority: string;
}

const saved = new WeakMap<HTMLElement, Saved>();
const marked = new Set<HTMLElement>();

function isMarked(state: FieldState): state is Marked {
  return state === 'filled' || state === 'review' || state === 'sensitive' || state === 'missing';
}

/** Marks an element for a field state (no mark for empty, kept and done fields). */
export function mark(target: Element, state: FieldState): void {
  if (!(target instanceof HTMLElement)) return;
  if (!isMarked(state)) {
    unmark(target);
    return;
  }
  if (!saved.has(target)) {
    saved.set(target, {
      outline: target.style.getPropertyValue('outline'),
      outlinePriority: target.style.getPropertyPriority('outline'),
      offset: target.style.getPropertyValue('outline-offset'),
      offsetPriority: target.style.getPropertyPriority('outline-offset'),
    });
  }
  target.style.setProperty('outline', STYLE[state].outline, 'important');
  target.style.setProperty('outline-offset', '2px', 'important');
  marked.add(target);
}

export function unmark(target: Element): void {
  if (!(target instanceof HTMLElement)) return;
  const before = saved.get(target);
  if (before === undefined) return;
  restore(target, 'outline', before.outline, before.outlinePriority);
  restore(target, 'outline-offset', before.offset, before.offsetPriority);
  saved.delete(target);
  marked.delete(target);
}

function restore(target: HTMLElement, property: string, value: string, priority: string): void {
  if (value === '') target.style.removeProperty(property);
  else target.style.setProperty(property, value, priority);
}

export function unmarkAll(): void {
  for (const target of [...marked]) unmark(target);
}

/** A short pulse on the field "Next field to review" brought into view. */
export function flash(target: Element): void {
  if (!(target instanceof HTMLElement) || !marked.has(target)) return;
  const outline = target.style.getPropertyValue('outline');
  target.style.setProperty('outline-offset', '5px', 'important');
  setTimeout(() => {
    if (marked.has(target) && target.style.getPropertyValue('outline') === outline) target.style.setProperty('outline-offset', '2px', 'important');
  }, 700);
}
