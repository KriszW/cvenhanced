// The shape a detected job listing travels in: from the content script to the service worker,
// into the side panel, and (in the jobs slice) to the backend, which accepts exactly this shape.
// Documented in docs/design.md ("Browser extension", "ListingCapture").

export const LISTING_SOURCES = [
  'linkedin',
  'indeed',
  'glassdoor',
  'greenhouse',
  'lever',
  'workday',
  'smartrecruiters',
  'ashby',
  'teamtailor',
  'personio',
  'stepstone',
  'profession_hu',
  'generic',
] as const;
export type ListingSource = (typeof LISTING_SOURCES)[number];

/** How the listing was found: a site extractor, schema.org JobPosting data, or page heuristics. */
export const DETECTION_METHODS = ['site', 'json_ld', 'heuristic'] as const;
export type DetectionMethod = (typeof DETECTION_METHODS)[number];

export const WORKPLACE_TYPES = ['onsite', 'hybrid', 'remote'] as const;
export type WorkplaceType = (typeof WORKPLACE_TYPES)[number];

/** A labelled fact from the page that fits no other field (deadline, team, contact, …). */
export interface ExtraInfo {
  label: string;
  value: string;
}

export interface ListingCapture {
  /** The page the listing was read from (http or https). */
  url: string;
  /** `<link rel="canonical">` (or `og:url`) when the page states one. */
  canonical_url?: string;
  source: ListingSource;
  detection: DetectionMethod;
  title?: string;
  company?: string;
  location?: string;
  /** As the page states it; schema.org values lower-cased (`full_time`, `part_time`, `contractor`, …). */
  employment_type?: string;
  workplace_type?: WorkplaceType;
  /** The salary as written on the page; never parsed into numbers here. */
  salary_text?: string;
  /** The whole description as plain text, trimmed, at most 60 000 characters. */
  description_text: string;
  requirements: string[];
  nice_to_have: string[];
  responsibilities: string[];
  benefits: string[];
  extra_info: ExtraInfo[];
  /** BCP 47 tag of the listing's language, from the page or a light heuristic. */
  language?: string;
  /** When the listing was posted (RFC 3339), if the page says. */
  posted_at?: string;
  /** Where to apply (http or https), if the page links it. */
  apply_url?: string;
  /** 0..1: how sure the detector is that this page is one job listing. */
  confidence: number;
  /** When it was captured (RFC 3339, UTC). */
  captured_at: string;
}

export const LISTING_LIMITS = {
  description: 60_000,
  field: 1_000,
  item: 2_000,
  items: 100,
  extraInfo: 50,
  label: 200,
  url: 2_048,
} as const;

/** A heuristic detection below this confidence sets no badge (site and JSON-LD always pass). */
export const BADGE_THRESHOLD = 0.6;

const LIST_FIELDS = ['requirements', 'nice_to_have', 'responsibilities', 'benefits'] as const;
const TEXT_FIELDS = ['title', 'company', 'location', 'employment_type', 'salary_text'] as const;
const KNOWN_KEYS = new Set<string>([
  'url',
  'canonical_url',
  'source',
  'detection',
  ...TEXT_FIELDS,
  'workplace_type',
  'description_text',
  ...LIST_FIELDS,
  'extra_info',
  'language',
  'posted_at',
  'apply_url',
  'confidence',
  'captured_at',
]);

/** Collapses runs of spaces and tabs, keeps single line breaks, trims, and caps the length. */
export function cleanText(value: string, max: number): string {
  const text = value
    .replace(/\r\n?/g, '\n')
    .replace(/[\t\f\v\u00a0\u2000-\u200b\u202f\u205f\u3000 ]+/g, ' ')
    .replace(/ *\n */g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
  return text.length > max ? text.slice(0, max).trimEnd() : text;
}

/** One-line text: every whitespace run becomes one space. */
export function cleanLine(value: string, max: number): string {
  const text = value.replace(/\s+/g, ' ').trim();
  return text.length > max ? text.slice(0, max).trimEnd() : text;
}

export function isHttpUrl(value: string): boolean {
  try {
    const url = new URL(value);
    return (url.protocol === 'http:' || url.protocol === 'https:') && url.username === '' && url.password === '';
  } catch {
    return false;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function optionalString(value: unknown, max: number): string | undefined | null {
  if (value === undefined) return undefined;
  if (typeof value !== 'string') return null;
  const text = cleanLine(value, max);
  return text === '' ? undefined : text;
}

function optionalUrl(value: unknown): string | undefined | null {
  if (value === undefined) return undefined;
  if (typeof value !== 'string' || value.length > LISTING_LIMITS.url || !isHttpUrl(value)) return null;
  return value;
}

function optionalDate(value: unknown): string | undefined | null {
  if (value === undefined) return undefined;
  if (typeof value !== 'string' || value.length > 64 || Number.isNaN(Date.parse(value))) return null;
  return value;
}

function stringList(value: unknown): string[] | null {
  if (!Array.isArray(value) || value.length > LISTING_LIMITS.items) return null;
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== 'string') return null;
    const text = cleanLine(item, LISTING_LIMITS.item);
    if (text !== '') out.push(text);
  }
  return out;
}

function extraInfoList(value: unknown): ExtraInfo[] | null {
  if (!Array.isArray(value) || value.length > LISTING_LIMITS.extraInfo) return null;
  const out: ExtraInfo[] = [];
  for (const item of value) {
    if (!isRecord(item) || typeof item.label !== 'string' || typeof item.value !== 'string') return null;
    if (Object.keys(item).some((k) => k !== 'label' && k !== 'value')) return null;
    const label = cleanLine(item.label, LISTING_LIMITS.label);
    const text = cleanLine(item.value, LISTING_LIMITS.item);
    if (label !== '' && text !== '') out.push({ label, value: text });
  }
  return out;
}

function oneOf<T extends string>(list: readonly T[], value: unknown): value is T {
  return typeof value === 'string' && (list as readonly string[]).includes(value);
}

/**
 * Checks a capture that arrived from another context (a content script, an edit in the panel)
 * and returns a cleaned copy: strings trimmed and capped, empty optional fields dropped. Returns
 * null when anything has the wrong type, an unknown key, or a URL that is not http(s).
 */
export function parseListingCapture(raw: unknown): ListingCapture | null {
  if (!isRecord(raw)) return null;
  if (Object.keys(raw).some((key) => !KNOWN_KEYS.has(key))) return null;

  const url = optionalUrl(raw.url);
  if (url === null || url === undefined) return null;
  const canonical = optionalUrl(raw.canonical_url);
  const applyUrl = optionalUrl(raw.apply_url);
  if (canonical === null || applyUrl === null) return null;
  if (!oneOf(LISTING_SOURCES, raw.source) || !oneOf(DETECTION_METHODS, raw.detection)) return null;
  if (raw.workplace_type !== undefined && !oneOf(WORKPLACE_TYPES, raw.workplace_type)) return null;
  if (typeof raw.description_text !== 'string') return null;
  if (typeof raw.confidence !== 'number' || !Number.isFinite(raw.confidence)) return null;
  if (raw.confidence < 0 || raw.confidence > 1) return null;
  const capturedAt = optionalDate(raw.captured_at);
  const postedAt = optionalDate(raw.posted_at);
  if (capturedAt === null || capturedAt === undefined || postedAt === null) return null;
  const language = optionalString(raw.language, 35);
  if (language === null || (language !== undefined && !/^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/.test(language))) {
    return null;
  }

  const capture: ListingCapture = {
    url,
    source: raw.source,
    detection: raw.detection,
    description_text: cleanText(raw.description_text, LISTING_LIMITS.description),
    requirements: [],
    nice_to_have: [],
    responsibilities: [],
    benefits: [],
    extra_info: [],
    confidence: raw.confidence,
    captured_at: capturedAt,
  };
  if (canonical !== undefined) capture.canonical_url = canonical;
  if (applyUrl !== undefined) capture.apply_url = applyUrl;
  if (postedAt !== undefined) capture.posted_at = postedAt;
  if (language !== undefined) capture.language = language;
  if (raw.workplace_type !== undefined) capture.workplace_type = raw.workplace_type;

  for (const field of TEXT_FIELDS) {
    const value = optionalString(raw[field], LISTING_LIMITS.field);
    if (value === null) return null;
    if (value !== undefined) capture[field] = value;
  }
  for (const field of LIST_FIELDS) {
    const list = stringList(raw[field]);
    if (list === null) return null;
    capture[field] = list;
  }
  const extra = extraInfoList(raw.extra_info);
  if (extra === null) return null;
  capture.extra_info = extra;
  return capture;
}
