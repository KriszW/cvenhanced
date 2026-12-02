// The page's visible main text, read only when the user asks for "Extract with AI". The browser's
// own rendering (innerText) decides what is visible; detached documents (tests) fall back to the
// markup walk of text.ts.
import { cleanLine, cleanText, LISTING_LIMITS } from '../shared/listing';
import { elementToText } from './text';

/** A main/article element shorter than this is not the main content; the body is read instead. */
const MIN_MAIN_CHARS = 200;
const LANG_TAG = /^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/;

function visibleText(el: Element, max: number): string {
  const rendered = (el as Partial<HTMLElement>).innerText;
  return cleanText(typeof rendered === 'string' && rendered !== '' ? rendered : elementToText(el, max), max);
}

/** The main content element: the longest of main, [role=main] and article, else the body. */
function mainElement(doc: Document): Element | null {
  let best: Element | null = null;
  let bestLength = 0;
  for (const el of doc.querySelectorAll('main, [role="main"], article')) {
    const length = el.textContent.length;
    if (length > bestLength) {
      best = el;
      bestLength = length;
    }
  }
  return bestLength >= MIN_MAIN_CHARS ? best : doc.body;
}

export function readPageText(doc: Document, max: number = LISTING_LIMITS.description): { title: string; text: string; lang: string } {
  const root = mainElement(doc);
  const text = root === null ? '' : visibleText(root, max);
  const lang = doc.documentElement.getAttribute('lang')?.trim() ?? '';
  return {
    title: cleanLine(doc.title, LISTING_LIMITS.field),
    text,
    lang: lang.length <= 35 && LANG_TAG.test(lang) ? lang : '',
  };
}
