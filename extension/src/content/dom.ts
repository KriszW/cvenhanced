// Small DOM helpers for the extractors. Everything here is read-only and never throws.
import { cleanLine, isHttpUrl, LISTING_LIMITS } from '../shared/listing';

/** Visible-ish text of an element on one line ('' when missing). */
export function textOf(el: Element | null | undefined, max: number = LISTING_LIMITS.field): string {
  if (!el) return '';
  return cleanLine(el.textContent, max);
}

/** The first selector that finds an element with text. */
export function firstText(root: ParentNode, selectors: readonly string[], max: number = LISTING_LIMITS.field): string {
  for (const selector of selectors) {
    for (const el of root.querySelectorAll(selector)) {
      const text = textOf(el, max);
      if (text !== '') return text;
    }
  }
  return '';
}

/** The first selector that finds an element (with some text, unless `allowEmpty`). */
export function firstElement(root: ParentNode, selectors: readonly string[], allowEmpty = false): Element | null {
  for (const selector of selectors) {
    for (const el of root.querySelectorAll(selector)) {
      if (allowEmpty || el.textContent.trim() !== '') return el;
    }
  }
  return null;
}

export function meta(doc: Document, key: string): string {
  for (const el of doc.querySelectorAll('meta')) {
    const name = el.getAttribute('property') ?? el.getAttribute('name') ?? el.getAttribute('itemprop');
    if (name !== null && name.toLowerCase() === key.toLowerCase()) {
      return cleanLine(el.getAttribute('content') ?? '', LISTING_LIMITS.field);
    }
  }
  return '';
}

/** An absolute http(s) URL for an href, or undefined. */
export function absoluteUrl(href: string | null | undefined, base: string): string | undefined {
  if (href === null || href === undefined || href.trim() === '') return undefined;
  try {
    const url = new URL(href.trim(), base).href;
    return isHttpUrl(url) && url.length <= LISTING_LIMITS.url ? url : undefined;
  } catch {
    return undefined;
  }
}

export function canonicalUrl(doc: Document, base: string): string | undefined {
  const link = doc.querySelector('link[rel~="canonical"]');
  return absoluteUrl(link?.getAttribute('href'), base) ?? absoluteUrl(meta(doc, 'og:url'), base);
}

export const APPLY_TEXT =
  /\b(apply|easy apply|apply now|apply for this job|submit application)\b|jelentkez|pályáz|bewerb/i;

/** The first link whose text looks like an "apply" control. */
export function applyLink(root: ParentNode, base: string): string | undefined {
  let checked = 0;
  for (const el of root.querySelectorAll('a[href]')) {
    if (++checked > 400) break;
    if (APPLY_TEXT.test(textOf(el, 80))) {
      const url = absoluteUrl(el.getAttribute('href'), base);
      if (url !== undefined) return url;
    }
  }
  return undefined;
}

/** Strings in the order given, without empty ones and duplicates (case-insensitive). */
export function uniqueTexts(values: readonly (string | undefined)[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const value of values) {
    const text = value?.trim() ?? '';
    const key = text.toLowerCase();
    if (text !== '' && !seen.has(key)) {
      seen.add(key);
      out.push(text);
    }
  }
  return out;
}
