// DOM helpers of the autofill script: a walk through the frame's document in page order that
// also enters shadow roots (Workday- and SmartRecruiters-style components), visibility, and the
// ancestor chain across shadow hosts. Read-only; never throws into the page.

/** Elements walked at most per scan, so a huge page cannot stall the tab. */
export const MAX_NODES = 60_000;

/**
 * The shadow root of an element when the script may enter it: open roots, and closed ones
 * through chrome.dom (content scripts only).
 */
export function shadowOf(el: Element): ShadowRoot | null {
  if (el.shadowRoot !== null) return el.shadowRoot;
  // Closed roots live on components (custom elements); asking for every element would be slow.
  if (!(el instanceof HTMLElement) || !el.localName.includes('-')) return null;
  try {
    return chrome.dom.openOrClosedShadowRoot(el);
  } catch {
    // Not in a content script (no chrome.dom), or no shadow root.
    return null;
  }
}

/**
 * Visits every element under `root` in page order (a host's shadow tree before its light
 * children, as it renders). `visit` returns 'skip' to leave an element's subtree out and false to
 * stop; the walk also stops when the budget runs out.
 */
export function walk(root: Document | ShadowRoot | Element, visit: (el: Element) => boolean | 'skip' | undefined): void {
  let budget = MAX_NODES;
  const stack: Element[] = [];
  const pushChildren = (parent: ParentNode): void => {
    const children = parent.children;
    for (let i = children.length - 1; i >= 0; i--) {
      const child = children[i];
      if (child !== undefined) stack.push(child);
    }
  };
  if (root instanceof Element) stack.push(root);
  else pushChildren(root);
  while (stack.length > 0 && budget-- > 0) {
    const el = stack.pop();
    if (el === undefined) break;
    const verdict = visit(el);
    if (verdict === false) return;
    if (verdict === 'skip') continue;
    const tag = el.tagName;
    if (tag === 'SCRIPT' || tag === 'STYLE' || tag === 'TEMPLATE' || tag === 'NOSCRIPT' || tag === 'IFRAME' || tag === 'SVG' || tag === 'svg') continue;
    const shadow = shadowOf(el);
    // Pushed last-first: the shadow tree (what renders) comes before the light children.
    pushChildren(el);
    if (shadow !== null) pushChildren(shadow);
  }
}

/** The parent element, crossing from a shadow root to its host. */
export function parentAcross(el: Element): Element | null {
  if (el.parentElement !== null) return el.parentElement;
  const root = el.getRootNode();
  return root instanceof ShadowRoot ? root.host : null;
}

/** The element and its ancestors, crossing shadow boundaries, nearest first. */
export function* ancestors(el: Element, includeSelf = false): Generator<Element> {
  let current: Element | null = includeSelf ? el : parentAcross(el);
  let guard = 0;
  while (current !== null && guard++ < 200) {
    yield current;
    current = parentAcross(current);
  }
}

/** The closest element matching a selector, crossing shadow boundaries. */
export function closestAcross(el: Element, selector: string): Element | null {
  for (const node of ancestors(el, true)) {
    try {
      if (node.matches(selector)) return node;
    } catch {
      return null;
    }
  }
  return null;
}

/** Looks an id up in the element's own tree (document or shadow root), then in the document. */
export function byId(el: Element, id: string): Element | null {
  if (id === '') return null;
  const root = el.getRootNode();
  if (root instanceof ShadowRoot || root instanceof Document) {
    const found = root.getElementById(id);
    if (found !== null) return found;
  }
  return el.ownerDocument.getElementById(id);
}

/** Whether the browser lays the page out (a real browser; jsdom has no layout). */
function hasLayout(doc: Document): boolean {
  return doc.documentElement.getClientRects().length > 0;
}

/** A control drawn a few pixels small (a visually hidden input behind a styled stand-in). */
export function isTiny(el: Element): boolean {
  if (!hasLayout(el.ownerDocument)) return false;
  const rect = el.getBoundingClientRect();
  return rect.width < 6 || rect.height < 6;
}

function styleHides(el: Element): boolean {
  if (el.hasAttribute('hidden') || (el.getAttribute('aria-hidden') === 'true' && el.tagName !== 'INPUT')) return true;
  if (el instanceof HTMLElement && el.style.display === 'none') return true;
  const view = el.ownerDocument.defaultView;
  if (view === null) return false;
  const style = view.getComputedStyle(el);
  return style.display === 'none' || style.visibility === 'hidden' || style.visibility === 'collapse';
}

/**
 * Whether the owner can see the element now: rendered (a layout box), not hidden by it or an
 * ancestor. A form's other steps (display: none) and collapsed sections are not visible.
 */
export function isVisible(el: Element): boolean {
  if (hasLayout(el.ownerDocument) && el.getClientRects().length === 0) return false;
  for (const node of ancestors(el, true)) {
    if (styleHides(node)) return false;
  }
  return true;
}

/**
 * Visibility for controls that pages often hide behind a styled stand-in (a file input behind a
 * drop zone, a radio behind a card): the control, else its label, else its parent.
 */
export function isVisibleControl(el: Element): boolean {
  if (isVisible(el)) return true;
  const labels = el instanceof HTMLInputElement ? el.labels : null;
  if (labels !== null) {
    for (const label of labels) if (isVisible(label)) return true;
  }
  const parent = parentAcross(el);
  return parent !== null && isVisible(parent);
}

/**
 * Text of an element as the owner reads it, without the text of form controls inside (a label
 * wrapping a select would otherwise read every option) and without hidden parts.
 */
export function readableText(el: Element, max = 2000): string {
  const parts: string[] = [];
  let length = 0;
  const visit = (node: Node): void => {
    if (length > max) return;
    if (node.nodeType === Node.TEXT_NODE) {
      const value = node.nodeValue ?? '';
      parts.push(value);
      length += value.length;
      return;
    }
    if (!(node instanceof Element)) return;
    const tag = node.tagName;
    // The controls inside an element are not its text (the root itself may be a button: its text is its value).
    if (node !== el && (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA' || tag === 'BUTTON' || tag === 'OPTION')) return;
    if (tag === 'SCRIPT' || tag === 'STYLE') return;
    if (node.hasAttribute('hidden') || node.getAttribute('aria-hidden') === 'true') return;
    if (node.getAttribute('role') === 'listbox') return;
    for (const child of node.childNodes) visit(child);
    if (/^(DIV|P|LI|BR|H[1-6]|LABEL|LEGEND|SPAN)$/.test(tag)) parts.push(' ');
  };
  visit(el);
  return parts.join('').replace(/\s+/g, ' ').trim();
}
