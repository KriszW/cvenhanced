// The generic detector for any other page: page signals give a score (the confidence), and the
// largest description-like block gives the text. Cheap signals first; the full score only runs
// when the cheap ones say "maybe".
import { cleanLine, LISTING_LIMITS } from '../shared/listing';
import { APPLY_TEXT, applyLink, canonicalUrl, meta, textOf } from './dom';
import { workplaceFrom, type ListingDraft } from './draft';
import { classifyHeading, splitSections } from './sections';
import { collectBlocks, elementToText } from './text';

const JOB_TITLE =
  /\b(engineer|developer|programmer|manager|analyst|designer|specialist|consultant|assistant|intern(ship)?|lead|director|coordinator|administrator|architect|scientist|technician|accountant|officer|representative|associate|executive|nurse|teacher|driver|operator|recruiter|writer|editor|product owner|scrum master|devops|sre|tester|qa|support|sales|marketing|controller|clerk|cashier|mechanic|electrician)\b|fejlesztő|mérnök|vezető|munkatárs|asszisztens|elemző|tanácsadó|gyakornok|specialista|ügyintéző|programozó|tesztelő|értékesítő|könyvelő|entwickler|ingenieur|berater|sachbearbeiter|leiter|werkstudent|praktikant|referent|kaufmann|kauffrau|\((?:m\/w\/d|w\/m\/d|m\/f\/d|f\/m\/d|all genders|gn)\)/i;
const JOB_URL = /\/(jobs?|careers?|karrier|karriere|allas|allasok|stellen|stellenangebote?|positions?|vacanc(y|ies)|openings?|opportunit(y|ies)|postings?|requisitions?)(\/|-|\.|$)/i;
const JOB_DOC_TITLE = /\b(jobs?|careers?|hiring|vacancy|position|opening)\b|állás|karrier|stellenangebot|stellenanzeige|karriere/i;
const EMPLOYMENT = /\b(full[- ]time|part[- ]time|permanent|fixed[- ]term|contract|freelance|internship)\b|teljes munkaidő|részmunkaidő|határozatlan|határozott idejű|vollzeit|teilzeit|unbefristet|befristet/i;
const SHOP = /add to (cart|bag|basket)|kosárba|in den warenkorb|buy now|vásárlás|jetzt kaufen|checkout/i;
const NON_JOB_TYPES = /^(article|newsarticle|blogposting|reportagenewsarticle|product|recipe|review|event|book|movie|offer)$/i;
const NON_JOB_OG = /^(article|product|og:product|book|video|music|profile)/i;

export interface GenericSignals {
  titleLooksLikeJob: boolean;
  urlLooksLikeJob: boolean;
  docTitleLooksLikeJob: boolean;
  applyControl: boolean;
  sectionKinds: number;
  employmentTerms: boolean;
  shopping: boolean;
  articleMarkup: boolean;
  nonJobStructuredData: boolean;
}

function headingText(doc: Document): string {
  return textOf(doc.querySelector('h1'), 300);
}

function hasApplyControl(doc: Document): boolean {
  let checked = 0;
  for (const el of doc.querySelectorAll('a, button, input[type="submit"], [role="button"]')) {
    if (++checked > 600) return false;
    const label = el instanceof HTMLInputElement ? el.value : textOf(el, 80) || (el.getAttribute('aria-label') ?? '');
    if (label.length <= 60 && APPLY_TEXT.test(label)) return true;
  }
  return false;
}

function nonJobStructuredData(doc: Document): boolean {
  for (const script of doc.querySelectorAll('script')) {
    if ((script.getAttribute('type') ?? '').toLowerCase() !== 'application/ld+json') continue;
    const types = script.textContent.slice(0, 50_000).match(/"@type"\s*:\s*"([^"]+)"/g) ?? [];
    for (const raw of types) {
      const type = /"([^"]+)"$/.exec(raw)?.[1] ?? '';
      if (NON_JOB_TYPES.test(type.replace(/^.*[/:]/, ''))) return true;
    }
  }
  for (const el of doc.querySelectorAll('[itemtype]')) {
    if (/schema\.org\/(Article|NewsArticle|BlogPosting|Product)/i.test(el.getAttribute('itemtype') ?? '')) return true;
  }
  return NON_JOB_OG.test(meta(doc, 'og:type'));
}

function articleMarkup(doc: Document): boolean {
  const article = doc.querySelector('article');
  if (!article) return false;
  const byline = article.querySelector('[rel="author"], .author, .byline, [itemprop="author"], address');
  const published = doc.querySelector('time[datetime], meta[property="article:published_time"]');
  return byline !== null && published !== null;
}

/** Headings in the page that open one of the four sections, counted by kind. */
function sectionKinds(root: ParentNode): number {
  const kinds = new Set<string>();
  let checked = 0;
  for (const el of root.querySelectorAll('h1, h2, h3, h4, h5, h6, strong, b, [role="heading"], dt')) {
    if (++checked > 300) break;
    const text = textOf(el, 120);
    if (text.length > 80) continue;
    const key = classifyHeading(text);
    if (key !== null) kinds.add(key);
  }
  return kinds.size;
}

/** The cheap part: URL, document title, h1, an apply control. */
export function quickGenericCheck(doc: Document, url: URL): boolean {
  const title = headingText(doc);
  const jobish = JOB_URL.test(url.pathname) || JOB_DOC_TITLE.test(doc.title) || JOB_TITLE.test(title) || JOB_TITLE.test(doc.title);
  return jobish && (hasApplyControl(doc) || sectionKinds(doc) >= 2);
}

export function genericSignals(doc: Document, url: URL): GenericSignals {
  const bodyText = doc.body.textContent.slice(0, 30_000);
  return {
    titleLooksLikeJob: JOB_TITLE.test(headingText(doc)),
    urlLooksLikeJob: JOB_URL.test(url.pathname),
    docTitleLooksLikeJob: JOB_DOC_TITLE.test(doc.title) || JOB_TITLE.test(doc.title),
    applyControl: hasApplyControl(doc),
    sectionKinds: sectionKinds(doc),
    employmentTerms: EMPLOYMENT.test(bodyText),
    shopping: SHOP.test(bodyText),
    articleMarkup: articleMarkup(doc),
    nonJobStructuredData: nonJobStructuredData(doc),
  };
}

/** 0..0.85: the generic detector is never as sure as a site extractor or JSON-LD. */
export function scoreSignals(s: GenericSignals): number {
  let score = 0;
  if (s.titleLooksLikeJob) score += 0.2;
  if (s.urlLooksLikeJob) score += 0.1;
  if (s.docTitleLooksLikeJob) score += 0.05;
  if (s.applyControl) score += 0.25;
  if (s.sectionKinds >= 3) score += 0.35;
  else if (s.sectionKinds === 2) score += 0.25;
  else if (s.sectionKinds === 1) score += 0.1;
  if (s.employmentTerms) score += 0.05;
  if (s.shopping) score -= 0.4;
  if (s.articleMarkup) score -= 0.3;
  if (s.nonJobStructuredData) score -= 0.4;
  return Math.max(0, Math.min(0.85, score));
}

const DESCRIPTION_CANDIDATES = [
  '[itemprop="description"]',
  '[id*="job-description" i]',
  '[class*="job-description" i]',
  '[id*="jobdescription" i]',
  '[class*="jobdescription" i]',
  '[class*="job-details" i]',
  '[class*="posting" i]',
  '[id*="description" i]',
  '[class*="description" i]',
  'main article',
  'article',
  'main',
  '[role="main"]',
];

/** The element that most likely holds the description. */
export function descriptionRoot(doc: Document): Element | null {
  let best: Element | null = null;
  let bestScore = 0;
  let checked = 0;
  for (const selector of DESCRIPTION_CANDIDATES) {
    let found: NodeListOf<Element>;
    try {
      found = doc.querySelectorAll(selector);
    } catch {
      continue; // An engine without the "i" attribute flag.
    }
    for (const el of found) {
      if (++checked > 200) break;
      const length = el.textContent.length;
      if (length < 200) continue;
      const kinds = sectionKinds(el);
      const score = length + kinds * 5_000;
      if (score > bestScore) {
        best = el;
        bestScore = score;
      }
    }
    if (best && sectionKinds(best) >= 2) break;
  }
  return best ?? doc.body;
}

function companyGuess(doc: Document): string {
  const candidates = [
    textOf(doc.querySelector('[itemprop="hiringOrganization"]'), 200),
    textOf(doc.querySelector('[class*="company-name" i], [class*="companyName" i], [data-company]'), 200),
    meta(doc, 'og:site_name'),
  ];
  return candidates.find((c) => c !== '' && c.length <= 120) ?? '';
}

function locationGuess(doc: Document): string {
  const el = doc.querySelector('[itemprop="jobLocation"], [class*="job-location" i], [class*="joblocation" i], [data-location]');
  return el ? textOf(el, 300) : '';
}

function titleGuess(doc: Document): string {
  const h1 = headingText(doc);
  if (h1 !== '') return h1;
  const og = meta(doc, 'og:title');
  if (og !== '') return og;
  // "Title | Site" → "Title"
  return cleanLine(doc.title.split(/\s[|–-]\s/)[0] ?? '', LISTING_LIMITS.field);
}

/** A draft of whatever the page offers; the caller decides by the score whether it is a listing. */
export function extractGeneric(doc: Document, url: URL, deadline: number): ListingDraft {
  const root = descriptionRoot(doc);
  const draft: ListingDraft = {};
  const title = titleGuess(doc);
  if (title !== '') draft.title = title;
  const company = companyGuess(doc);
  if (company !== '') draft.company = company;
  const location = locationGuess(doc);
  if (location !== '') draft.location = location;
  if (root) {
    draft.description_text = elementToText(root);
    Object.assign(draft, splitSections(collectBlocks(root, deadline)));
  }
  const workplace = workplaceFrom(location, title);
  if (workplace !== undefined) draft.workplace_type = workplace;
  const apply = applyLink(doc, url.href);
  if (apply !== undefined) draft.apply_url = apply;
  const canonical = canonicalUrl(doc, url.href);
  if (canonical !== undefined) draft.canonical_url = canonical;
  return draft;
}
