// Detection order (D-13): a site extractor for the hostname (merged with the page's JSON-LD),
// else schema.org JobPosting JSON-LD, else the generic heuristic. Never throws; work is capped.
import { BADGE_THRESHOLD, type ListingCapture } from '../shared/listing';
import type { ScanMode } from '../shared/messages';
import { canonicalUrl } from './dom';
import { finishCapture, mergeDrafts, type ListingDraft } from './draft';
import { extractGeneric, genericSignals, quickGenericCheck, scoreSignals } from './generic';
import { extractJsonLd } from './jsonld';
import { detectLanguage } from './language';
import { siteFor } from './sites';

export interface DetectOptions {
  mode: ScanMode;
  now?: Date;
  /** Time budget for one detection, in milliseconds. */
  budgetMs?: number;
}

const clock = (): number => (typeof performance === 'undefined' ? Date.now() : performance.now());

function hasJobPostingScript(doc: Document): boolean {
  let checked = 0;
  for (const script of doc.querySelectorAll('script')) {
    if (++checked > 200) break;
    if ((script.getAttribute('type') ?? '').toLowerCase() === 'application/ld+json' && script.textContent.includes('JobPosting')) {
      return true;
    }
  }
  return false;
}

/**
 * The cheap check that runs on every page: a supported site's job URL, a JobPosting script, or
 * a job-like URL/title together with an apply control or section headings. Only when it says
 * yes does the full detection run.
 */
export function looksLikeJobPage(doc: Document, href: string): boolean {
  try {
    const url = new URL(href);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return false;
    if (siteFor(url)?.isJobUrl(url) === true) return true;
    return hasJobPostingScript(doc) || quickGenericCheck(doc, url);
  } catch {
    return false;
  }
}

function hasCore(draft: ListingDraft | null): draft is ListingDraft {
  if (!draft?.title) return false;
  return (draft.description_text ?? '').trim() !== '' || (draft.company ?? '') !== '';
}

function jsonLdConfidence(draft: ListingDraft): number {
  let value = 0.8;
  if (draft.company) value += 0.1;
  if ((draft.description_text ?? '').length >= 200) value += 0.05;
  return value;
}

/** The listing on the page, or null. `generic` mode ignores the threshold ("Scan this page"). */
export function detectListing(doc: Document, href: string, options: DetectOptions): ListingCapture | null {
  try {
    const deadline = clock() + (options.budgetMs ?? 200);
    const now = options.now ?? new Date();
    const url = new URL(href);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return null;
    const site = siteFor(url);

    let draft: ListingDraft | null = null;
    let detection: ListingCapture['detection'] = 'heuristic';
    let confidence = 0;
    let source: ListingCapture['source'] = site?.source ?? 'generic';

    if (options.mode === 'auto') {
      const jsonLd = extractJsonLd(doc, deadline);
      const fromSite = site?.isJobUrl(url) === true ? site.extract(doc, url, deadline) : null;
      if (hasCore(fromSite)) {
        draft = jsonLd ? mergeDrafts(fromSite, jsonLd) : fromSite;
        detection = 'site';
        confidence = jsonLd ? 0.97 : 0.9;
      } else if (hasCore(jsonLd)) {
        draft = jsonLd;
        detection = 'json_ld';
        confidence = jsonLdConfidence(jsonLd);
      }
    }
    if (draft === null) {
      const score = scoreSignals(genericSignals(doc, url));
      if (options.mode === 'auto' && score < BADGE_THRESHOLD) return null;
      draft = extractGeneric(doc, url, deadline);
      if (options.mode === 'generic') {
        const jsonLd = extractJsonLd(doc, deadline);
        if (jsonLd) draft = mergeDrafts(draft, jsonLd);
      }
      if (!draft.title && !draft.description_text) return null;
      detection = 'heuristic';
      confidence = score;
      source = site?.source ?? 'generic';
    }

    draft.canonical_url ??= canonicalUrl(doc, url.href);
    draft.language ??= detectLanguage(draft.description_text ?? '', doc.documentElement.getAttribute('lang'));
    return finishCapture({ url: url.href, source, detection, confidence, draft, now });
  } catch {
    return null;
  }
}

/** Whether a site's listing renders late or changes without a page load (watch the DOM). */
export function isSpaSite(href: string): boolean {
  try {
    return siteFor(new URL(href))?.spa === true;
  } catch {
    return false;
  }
}
