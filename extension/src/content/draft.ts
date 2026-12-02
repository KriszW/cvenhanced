// The pieces an extractor finds, before they become one ListingCapture: merging (site extractor
// + JSON-LD, preferring the richer value) and finishing (sections, language, confidence).
import {
  cleanLine,
  cleanText,
  LISTING_LIMITS,
  type DetectionMethod,
  type ExtraInfo,
  type ListingCapture,
  type ListingSource,
  type WorkplaceType,
} from '../shared/listing';

export interface ListingDraft {
  title?: string;
  company?: string;
  location?: string;
  employment_type?: string;
  workplace_type?: WorkplaceType;
  salary_text?: string;
  description_text?: string;
  requirements?: string[];
  nice_to_have?: string[];
  responsibilities?: string[];
  benefits?: string[];
  extra_info?: ExtraInfo[];
  language?: string;
  posted_at?: string;
  apply_url?: string;
  canonical_url?: string;
}

const STRING_KEYS = [
  'title',
  'company',
  'location',
  'employment_type',
  'salary_text',
  'description_text',
  'language',
  'posted_at',
  'apply_url',
  'canonical_url',
] as const;
const LIST_KEYS = ['requirements', 'nice_to_have', 'responsibilities', 'benefits'] as const;

function richer(a: string | undefined, b: string | undefined): string | undefined {
  const x = a?.trim() ?? '';
  const y = b?.trim() ?? '';
  if (x === '') return y === '' ? undefined : y;
  if (y === '') return x;
  return y.length > x.length ? y : x;
}

/** Merges two drafts field by field: the longer text, the longer list, the union of extra_info. */
export function mergeDrafts(primary: ListingDraft, secondary: ListingDraft): ListingDraft {
  const out: ListingDraft = {};
  for (const key of STRING_KEYS) {
    const value = key === 'posted_at' || key === 'language' ? (primary[key] ?? secondary[key]) : richer(primary[key], secondary[key]);
    if (value !== undefined) out[key] = value;
  }
  for (const key of LIST_KEYS) {
    const a = primary[key] ?? [];
    const b = secondary[key] ?? [];
    out[key] = b.length > a.length ? b : a;
  }
  const extra = [...(primary.extra_info ?? [])];
  for (const item of secondary.extra_info ?? []) {
    if (!extra.some((e) => e.label.toLowerCase() === item.label.toLowerCase())) extra.push(item);
  }
  out.extra_info = extra;
  const workplace = primary.workplace_type ?? secondary.workplace_type;
  if (workplace !== undefined) out.workplace_type = workplace;
  return out;
}

const REMOTE = /\b(fully remote|remote(?:[- ]first)?|work from home|wfh|telecommute)\b|távmunka|home[- ]?office|100\s?% remote/i;
const HYBRID = /\bhybrid\b|hibrid|teilweise home[- ]?office|részben (?:home[- ]?office|távmunka)/i;
const ONSITE = /\b(on[- ]?site|in[- ]office|office[- ]based)\b|irodai munkavégzés|helyszíni|vor ort|präsenz/i;

/** A workplace type from short metadata text (title, location, labels), never from the body. */
export function workplaceFrom(...texts: (string | undefined)[]): WorkplaceType | undefined {
  const text = texts.filter((t) => t !== undefined).join(' | ');
  if (HYBRID.test(text)) return 'hybrid';
  if (REMOTE.test(text)) return 'remote';
  if (ONSITE.test(text)) return 'onsite';
  return undefined;
}

export interface FinishInput {
  url: string;
  source: ListingSource;
  detection: DetectionMethod;
  confidence: number;
  draft: ListingDraft;
  now: Date;
}

/** The final, capped capture. */
export function finishCapture({ url, source, detection, confidence, draft, now }: FinishInput): ListingCapture {
  const capture: ListingCapture = {
    url,
    source,
    detection,
    description_text: cleanText(draft.description_text ?? '', LISTING_LIMITS.description),
    requirements: capList(draft.requirements),
    nice_to_have: capList(draft.nice_to_have),
    responsibilities: capList(draft.responsibilities),
    benefits: capList(draft.benefits),
    extra_info: (draft.extra_info ?? []).slice(0, LISTING_LIMITS.extraInfo),
    confidence: Math.round(Math.min(1, Math.max(0, confidence)) * 100) / 100,
    captured_at: now.toISOString(),
  };
  for (const key of ['title', 'company', 'location', 'employment_type', 'salary_text'] as const) {
    const value = cleanLine(draft[key] ?? '', LISTING_LIMITS.field);
    if (value !== '') capture[key] = value;
  }
  if (draft.workplace_type !== undefined) capture.workplace_type = draft.workplace_type;
  if (draft.language !== undefined) capture.language = draft.language;
  if (draft.posted_at !== undefined) capture.posted_at = draft.posted_at;
  if (draft.apply_url !== undefined) capture.apply_url = draft.apply_url;
  if (draft.canonical_url !== undefined) capture.canonical_url = draft.canonical_url;
  return capture;
}

function capList(list: string[] | undefined): string[] {
  return (list ?? [])
    .map((item) => cleanLine(item, LISTING_LIMITS.item))
    .filter((item) => item !== '')
    .slice(0, LISTING_LIMITS.items);
}

/** RFC 3339 for a date the page gives, or undefined when it does not parse. */
export function isoDate(value: unknown): string | undefined {
  if (typeof value !== 'string' || value.trim() === '' || value.length > 64) return undefined;
  const time = Date.parse(value.trim());
  return Number.isNaN(time) ? undefined : new Date(time).toISOString();
}
