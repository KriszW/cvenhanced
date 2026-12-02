// Splits a description into requirements / nice-to-have / responsibilities / benefits by its
// headings and list items, in English, Hungarian and German. Labelled facts (deadline, contact,
// team, …) become extra_info. Everything else stays only in description_text; the backend's AI
// refines it later.
import { cleanLine, LISTING_LIMITS, type ExtraInfo } from '../shared/listing';
import type { Block } from './text';

export type SectionKey = 'requirements' | 'nice_to_have' | 'responsibilities' | 'benefits';

export interface Sections {
  requirements: string[];
  nice_to_have: string[];
  responsibilities: string[];
  benefits: string[];
  extra_info: ExtraInfo[];
}

// Checked in this order: "Preferred qualifications" is nice-to-have before it is a requirement,
// "What you'll get" a benefit before "what you'll …" anything else.
const SECTION_PATTERNS: readonly (readonly [SectionKey, RegExp])[] = [
  [
    'nice_to_have',
    /\b(nice[- ]to[- ]haves?|bonus(?: points?)?|preferred(?: qualifications| skills| experience)?|desirable|desired skills|good to have|(?:would be|is) (?:a )?(?:plus|bonus|great|nice)|plus points?|extra points?|even better if|it'?s a plus)\b|előny|wünschenswert|von vorteil|idealerweise|pluspunkte?|ein plus/,
  ],
  [
    'benefits',
    /\b(benefits?|perks|what we offer|we offer|our offer|why (?:join|work)|compensation|what'?s in it for you|what you(?:'ll| will) get|rewards?)\b|amit kínálunk|amit nyújtunk|kínálunk|ajánlatunk|juttatás|amit adunk|wir bieten|was wir (?:dir |ihnen )?bieten|unser angebot|das bieten wir|deine vorteile|ihre vorteile|was (?:dich|sie) bei uns erwartet|darauf kannst du dich freuen/,
  ],
  [
    'responsibilities',
    /\b(responsibilities|what you(?:'ll| will) (?:do|be doing|work on)|your (?:role|tasks|mission|responsibilities|day|impact)|duties|in this role|day[- ]to[- ]day|tasks|what the job involves)\b|feladat|munkakör|mit fogsz csinálni|teendő|aufgaben|tätigkeit|das erwartet (?:dich|sie)|(?:ihre|deine) rolle|verantwortung/,
  ],
  [
    'requirements',
    /\b(requirements|qualifications|what you(?:'ll| will)? (?:need|bring)|who you are|about you|your profile|(?:required )?skills|must[- ]haves?|what we(?:'re| are) looking for|we(?:'re| are) looking for|you have|you bring|experience|expectations|who we(?:'re| are) looking for)\b|elvárás|követelmény|amit elvárunk|akit keresünk|szükséges|képesítés|profilod|amit hozol|anforderung|(?:ihr|dein) profil|qualifikation|was (?:du|sie) mitbring|das bringst du mit|das bringen sie mit|voraussetzung|kenntnisse|wen wir suchen/,
  ],
];

const EXTRA_LABEL =
  /\b(deadline|apply by|closing date|application (?:deadline|closes)|start(?:ing)? date|contact|recruiter|hiring manager|team|department|reference|job id|req(?:uisition)?\.? id|salary|pay range|working hours|schedule|travel|contract(?: type)?|languages?|seniority(?: level)?|employment type|job type|location|industr(?:y|ies)|job function)\b|határidő|kezdés|munkavégzés helye|kapcsolat|kapcsolattartó|csapat|osztály|fizetés|bérezés|munkaidő|nyelv|referenciaszám|foglalkoztatás|bewerbungsfrist|eintrittsdatum|startdatum|ansprechpartner|kontakt|abteilung|gehalt|vergütung|arbeitszeit|referenznummer|kennziffer|sprachen?|anstellungsart/;

function normalise(text: string): string {
  return text
    .toLowerCase()
    .replace(/[\u2018\u2019\u02bc`´]/g, "'")
    .replace(/^[^\p{L}\p{N}]+/u, '')
    .replace(/[\s:：.!?]+$/u, '')
    .trim();
}

/** The section a heading opens, or null when it is not one of the four. */
export function classifyHeading(text: string): SectionKey | null {
  const value = normalise(text);
  if (value === '' || value.length > 80) return null;
  for (const [key, pattern] of SECTION_PATTERNS) {
    if (pattern.test(value)) return key;
  }
  return null;
}

/** Whether a label names a fact worth keeping as extra_info. */
export function isExtraLabel(text: string): boolean {
  const value = normalise(text);
  return value !== '' && value.length <= 60 && EXTRA_LABEL.test(value);
}

export function emptySections(): Sections {
  return { requirements: [], nice_to_have: [], responsibilities: [], benefits: [], extra_info: [] };
}

const LABEL_VALUE = /^([^:：]{2,50})[:：]\s*(.{1,300})$/;

function pushItem(list: string[], text: string): void {
  const item = cleanLine(text, LISTING_LIMITS.item);
  if (item !== '' && list.length < LISTING_LIMITS.items && !list.includes(item)) list.push(item);
}

function pushExtra(extra: ExtraInfo[], label: string, value: string): void {
  const l = cleanLine(label, LISTING_LIMITS.label);
  const v = cleanLine(value, LISTING_LIMITS.item);
  if (l === '' || v === '' || extra.length >= LISTING_LIMITS.extraInfo) return;
  if (extra.some((e) => e.label.toLowerCase() === l.toLowerCase() && e.value === v)) return;
  extra.push({ label: l, value: v });
}

/**
 * Reads blocks in order. A heading opens one of the four sections (or "other"); list items and
 * short lines under it are its items. A heading that is itself a label (e.g. "Application
 * deadline") takes the next line as its value. "Label: value" lines and dl/table pairs with a
 * known label become extra_info; "Requirements: X" puts X into requirements. initial is the
 * section that text before the first heading belongs to (a page part that is one section).
 */
export function splitSections(blocks: readonly Block[], initial: SectionKey | null = null): Sections {
  const out = emptySections();
  let current: SectionKey | 'other' | null = initial;
  let pendingLabel: string | null = null;

  for (const block of blocks) {
    if (block.kind === 'heading' && block.inferred && block.text.length > 40) {
      // A long bold line is a point of the current section, not a new section.
      if (current !== null && current !== 'other') pushItem(out[current], block.text);
      continue;
    }
    if (block.kind === 'heading') {
      const key = classifyHeading(block.text);
      if (key !== null) {
        current = key;
        pendingLabel = null;
        continue;
      }
      if (isExtraLabel(block.text)) {
        pendingLabel = block.text;
        current = 'other';
        continue;
      }
      // In a page part that is one section, its own title ("Job Description") changes nothing.
      if (initial !== null) continue;
      current = 'other';
      pendingLabel = null;
      continue;
    }

    if (block.kind === 'pair') {
      const key = classifyHeading(block.label);
      if (key !== null) pushItem(out[key], block.value);
      else if (isExtraLabel(block.label)) pushExtra(out.extra_info, block.label, block.value);
      continue;
    }

    if (pendingLabel !== null) {
      pushExtra(out.extra_info, pendingLabel, block.text);
      pendingLabel = null;
      continue;
    }

    if (block.kind === 'line') {
      const match = LABEL_VALUE.exec(block.text);
      if (match?.[1] !== undefined && match[2] !== undefined) {
        const key = classifyHeading(match[1]);
        if (key !== null) {
          current = key;
          pushItem(out[key], match[2]);
          continue;
        }
        if (isExtraLabel(match[1])) {
          pushExtra(out.extra_info, match[1], match[2]);
          continue;
        }
      }
    }

    if (current !== null && current !== 'other') {
      // Items always count; a plain line counts when it is short enough to be one point.
      if (block.kind === 'item' || block.text.length <= 400) pushItem(out[current], block.text);
    }
  }
  return out;
}
