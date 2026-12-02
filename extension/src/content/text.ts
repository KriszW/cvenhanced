// Turns description markup into plain text and into "blocks" (headings, list items, lines,
// label/value pairs) that the section splitter reads. Works on live pages and on detached
// documents from DOMParser (JSON-LD descriptions); never fetches or runs anything.
import { cleanLine, cleanText, LISTING_LIMITS } from '../shared/listing';

const SKIP = new Set([
  'SCRIPT',
  'STYLE',
  'NOSCRIPT',
  'TEMPLATE',
  'SVG',
  'IFRAME',
  'OBJECT',
  'CANVAS',
  'BUTTON',
  'INPUT',
  'SELECT',
  'TEXTAREA',
  'FORM',
  'NAV',
  'HEAD',
]);

const BLOCK = new Set([
  'ADDRESS',
  'ARTICLE',
  'ASIDE',
  'BLOCKQUOTE',
  'DD',
  'DIV',
  'DL',
  'DT',
  'FIELDSET',
  'FIGCAPTION',
  'FIGURE',
  'FOOTER',
  'H1',
  'H2',
  'H3',
  'H4',
  'H5',
  'H6',
  'HEADER',
  'HR',
  'LI',
  'MAIN',
  'OL',
  'P',
  'PRE',
  'SECTION',
  'TABLE',
  'TBODY',
  'THEAD',
  'TR',
  'TD',
  'TH',
  'UL',
]);

const HEADING = new Set(['H1', 'H2', 'H3', 'H4', 'H5', 'H6']);
const EMPHASIS = new Set(['STRONG', 'B', 'U', 'EM']);
const BULLET = /^\s*(?:[-*\u2022\u2023\u2043\u2219\u25aa\u25cf\u25e6\u2013\u2014\u00b7\u2713\u2714\u27a2>]|\d{1,2}[.)])\s+/;

/** Node budget for one walk, so a huge page cannot stall the tab. */
const MAX_NODES = 25_000;

function isHidden(el: Element): boolean {
  if (el.hasAttribute('hidden') || el.getAttribute('aria-hidden') === 'true') return true;
  const style = el.getAttribute('style') ?? '';
  return /display\s*:\s*none|visibility\s*:\s*hidden/i.test(style);
}

function tagOf(node: Node): string {
  return node.nodeType === 1 ? (node as Element).tagName.toUpperCase() : '';
}

/** Plain text of an element: blocks on their own lines, list items as "- item". */
export function elementToText(root: Node, max: number = LISTING_LIMITS.description): string {
  const parts: string[] = [];
  let nodes = 0;
  let length = 0;
  const walk = (node: Node): void => {
    if (++nodes > MAX_NODES || length > max * 1.2) return;
    if (node.nodeType === 3) {
      const value = node.nodeValue ?? '';
      parts.push(value);
      length += value.length;
      return;
    }
    if (node.nodeType !== 1 && node.nodeType !== 9 && node.nodeType !== 11) return;
    const tag = tagOf(node);
    if (SKIP.has(tag) || (node.nodeType === 1 && isHidden(node as Element))) return;
    if (tag === 'BR') {
      parts.push('\n');
      return;
    }
    const block = BLOCK.has(tag);
    if (block) parts.push('\n');
    if (tag === 'LI') parts.push('- ');
    for (const child of node.childNodes) walk(child);
    if (block) parts.push('\n');
  };
  walk(root);
  return cleanText(parts.join(''), max);
}

/** A detached document for an HTML string (scripts do not run, nothing is fetched). */
export function parseHtml(html: string): Document {
  let source = html;
  // Some pages escape the markup inside JSON-LD ("&lt;p&gt;"): unescape once.
  if (!/<[a-z!/]/i.test(source) && /&lt;[a-z/]/i.test(source)) {
    source = new DOMParser().parseFromString(source, 'text/html').body.textContent;
  }
  return new DOMParser().parseFromString(source, 'text/html');
}

/** Plain text of an HTML string. */
export function htmlToText(html: string, max: number = LISTING_LIMITS.description): string {
  return elementToText(parseHtml(html).body, max);
}

export type Block =
  | { kind: 'heading'; text: string; inferred: boolean }
  | { kind: 'item'; text: string }
  | { kind: 'line'; text: string }
  | { kind: 'pair'; label: string; value: string };

function hasBlockChild(el: Element): boolean {
  for (const child of el.children) {
    const tag = child.tagName.toUpperCase();
    if (BLOCK.has(tag) && tag !== 'HR') return true;
  }
  return false;
}

interface InlineLine {
  text: string;
  /** All of the line's text is bold/strong/underlined/emphasised: it reads as a heading. */
  emphasis: boolean;
}

/** Lines of an element that has no block children, split at <br>. */
function inlineLines(el: Element): InlineLine[] {
  const lines: InlineLine[] = [];
  let parts: string[] = [];
  let plain = false;
  let emphasised = false;
  const flush = (): void => {
    const text = cleanLine(parts.join(''), LISTING_LIMITS.item);
    if (text !== '') lines.push({ text, emphasis: emphasised && !plain });
    parts = [];
    plain = false;
    emphasised = false;
  };
  const walk = (node: Node, inEmphasis: boolean): void => {
    if (node.nodeType === 3) {
      const value = node.nodeValue ?? '';
      parts.push(value);
      if (value.trim() !== '') {
        if (inEmphasis) emphasised = true;
        else plain = true;
      }
      return;
    }
    const tag = tagOf(node);
    if (tag === '' || SKIP.has(tag) || isHidden(node as Element)) return;
    if (tag === 'BR') {
      flush();
      return;
    }
    for (const child of node.childNodes) walk(child, inEmphasis || EMPHASIS.has(tag));
  };
  for (const child of el.childNodes) walk(child, false);
  flush();
  return lines;
}

const stripColon = (text: string): string => text.replace(/[:：]\s*$/, '').trim();

function pushLine(blocks: Block[], line: string): void {
  if (BULLET.test(line)) {
    const text = line.replace(BULLET, '').trim();
    if (text !== '') blocks.push({ kind: 'item', text });
  } else if (line.length <= 80 && /[:：]$/.test(line)) {
    blocks.push({ kind: 'heading', text: stripColon(line), inferred: true });
  } else {
    blocks.push({ kind: 'line', text: line });
  }
}

const now = (): number => (typeof performance === 'undefined' ? Date.now() : performance.now());

/**
 * Reads a description into blocks in document order. Headings are h1–h6, role="heading", a
 * paragraph that is only bold text, or a short line ending in a colon; list items and bullet
 * lines become items; dl/dt/dd and two-cell table rows become label/value pairs.
 */
export function collectBlocks(root: Element, deadline = Number.POSITIVE_INFINITY): Block[] {
  const blocks: Block[] = [];
  let nodes = 0;

  const visit = (el: Element): void => {
    if (++nodes > MAX_NODES || (nodes % 100 === 0 && now() > deadline)) return;
    const tag = el.tagName.toUpperCase();
    if (SKIP.has(tag) || isHidden(el)) return;

    if (HEADING.has(tag) || el.getAttribute('role') === 'heading') {
      const text = cleanLine(el.textContent, 300);
      if (text !== '') blocks.push({ kind: 'heading', text: stripColon(text), inferred: false });
      return;
    }
    if (tag === 'LI') {
      const isList = (n: Node): boolean => tagOf(n) === 'UL' || tagOf(n) === 'OL';
      const own = cleanLine(
        [...el.childNodes]
          .filter((n) => !isList(n))
          .map((n) => n.textContent ?? '')
          .join(' '),
        LISTING_LIMITS.item,
      );
      if (own !== '') blocks.push({ kind: 'item', text: own });
      for (const child of el.children) if (isList(child)) visit(child);
      return;
    }
    if (tag === 'DL') {
      let label = '';
      for (const child of el.children) {
        const childTag = child.tagName.toUpperCase();
        if (childTag === 'DT') label = stripColon(cleanLine(child.textContent, LISTING_LIMITS.label));
        else if (childTag === 'DD' && label !== '') {
          const value = cleanLine(child.textContent, LISTING_LIMITS.item);
          if (value !== '') blocks.push({ kind: 'pair', label, value });
        } else if (childTag === 'DIV') visit(child);
      }
      return;
    }
    if (tag === 'TR') {
      const cells = [...el.children].filter((c) => /^(TD|TH)$/i.test(c.tagName));
      if (cells.length === 2) {
        const label = stripColon(cleanLine(cells[0]?.textContent ?? '', LISTING_LIMITS.label));
        const value = cleanLine(cells[1]?.textContent ?? '', LISTING_LIMITS.item);
        if (label !== '' && value !== '') blocks.push({ kind: 'pair', label, value });
        return;
      }
    }
    if (hasBlockChild(el)) {
      // Mixed content: text between block children forms its own lines.
      let inline: string[] = [];
      const flush = (): void => {
        const text = cleanLine(inline.join(''), LISTING_LIMITS.item);
        if (text !== '') pushLine(blocks, text);
        inline = [];
      };
      for (const child of el.childNodes) {
        const childTag = tagOf(child);
        if (childTag !== '' && BLOCK.has(childTag)) {
          flush();
          visit(child as Element);
        } else if (childTag === 'BR') {
          flush();
        } else if (child.nodeType === 3 || (childTag !== '' && !SKIP.has(childTag))) {
          inline.push(child.textContent ?? '');
        }
      }
      flush();
      return;
    }
    for (const line of inlineLines(el)) {
      if (line.emphasis && line.text.length <= 100 && !BULLET.test(line.text)) {
        blocks.push({ kind: 'heading', text: stripColon(line.text), inferred: true });
      } else {
        pushLine(blocks, line.text);
      }
    }
  };

  visit(root);
  return blocks;
}

/** Blocks of plain text (a JSON-LD description without markup). */
export function textToBlocks(text: string): Block[] {
  const blocks: Block[] = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = cleanLine(raw, LISTING_LIMITS.item);
    if (line !== '') pushLine(blocks, line);
  }
  return blocks;
}
