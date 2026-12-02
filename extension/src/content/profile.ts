// Reads one page of the owner's LinkedIn profile into a ProfileRead: the profile page
// (/in/<handle>/: the name, headline and place, About, and the first entries of each section) or
// one section's "Show all" page (/in/<handle>/details/<section>/: every entry of it). It runs only
// when the side panel asks ("Read this page"), never on its own, reads only what the page shows,
// and never touches the page or the network.
//
// It relies on the page's structure, imitated by the synthetic pages in test/fixtures/profile/:
// a section is the <section> around an anchor (#experience, #education, …); an entry is a list
// item with a `.pvs-entity`, whose visible lines (the `visually-hidden` copies for screen readers
// left out) are its title, subtitle, dates and place, and whose `.pvs-entity__sub-components` hold
// its description (`.inline-show-more-text`) or, for several positions at one company, the
// positions themselves.
import { cleanLine, cleanText } from '../shared/listing';
import {
  emptyCapture,
  PROFILE_LIMITS,
  profilePageOf,
  type ProfileCapture,
  type ProfileCertification,
  type ProfileEducation,
  type ProfileLanguage,
  type ProfileListSection,
  type ProfilePosition,
  type ProfileProject,
  type ProfileRead,
  type ProfileSection,
} from '../shared/profile';

const SKIP = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'SVG', 'BUTTON', 'IFRAME', 'IMG']);
const BLOCK = new Set(['DIV', 'P', 'LI', 'UL', 'OL', 'SECTION', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'HEADER', 'FOOTER', 'ARTICLE', 'TABLE', 'TR', 'DT', 'DD']);
const MAX_NODES = 30_000;

/** Where each section sits on the profile page (the anchor ids). */
const ANCHORS: Record<ProfileListSection | 'about', readonly string[]> = {
  about: ['about'],
  experience: ['experience'],
  education: ['education'],
  skills: ['skills'],
  certifications: ['licenses_and_certifications', 'certifications'],
  languages: ['languages'],
  projects: ['projects'],
};

// ---- visible text ----------------------------------------------------------------------------

function isHidden(el: Element): boolean {
  if (el.hasAttribute('hidden') || el.classList.contains('visually-hidden') || el.classList.contains('a11y-text')) return true;
  const style = el.getAttribute('style') ?? '';
  if (/display\s*:\s*none|visibility\s*:\s*hidden/i.test(style)) return true;
  const view = el.ownerDocument.defaultView;
  if (view === null || el.className === '') return false;
  const computed = view.getComputedStyle(el);
  return computed.display === 'none' || computed.visibility === 'hidden';
}

/** The visible lines of an element (line breaks and blocks end a line), without `skip` subtrees. */
function textLines(root: Element, skip: (el: Element) => boolean = () => false): string[] {
  const parts: string[] = [];
  let nodes = 0;
  const walk = (node: Node): void => {
    if (++nodes > MAX_NODES) return;
    if (node.nodeType === 3) {
      parts.push(node.nodeValue ?? '');
      return;
    }
    if (node.nodeType !== 1) return;
    const el = node as Element;
    const tag = el.tagName.toUpperCase();
    if (SKIP.has(tag) || isHidden(el) || (el !== root && skip(el))) return;
    if (tag === 'BR') {
      parts.push('\n');
      return;
    }
    const block = BLOCK.has(tag);
    if (block) parts.push('\n');
    for (const child of el.childNodes) walk(child);
    if (block) parts.push('\n');
  };
  walk(root);
  const out: string[] = [];
  for (const raw of parts.join('').split('\n')) {
    const line = cleanLine(raw, PROFILE_LIMITS.line);
    // A line repeated right away is the same text twice (visible and accessible copies).
    if (line !== '' && out.at(-1) !== line) out.push(line);
  }
  return out;
}

// ---- dates -----------------------------------------------------------------------------------

/** Month names and their abbreviations in English, Hungarian and German (folded prefixes). */
const MONTHS: readonly (readonly string[])[] = [
  ['jan'],
  ['feb'],
  ['mar'],
  ['apr'],
  ['may', 'mai', 'maj'],
  ['jun'],
  ['jul'],
  ['aug'],
  ['sep', 'szep'],
  ['oct', 'okt'],
  ['nov'],
  ['dec', 'dez'],
];
/** "Until now" in English, Hungarian and German (folded). */
const PRESENT = new Set(['present', 'now', 'current', 'currently', 'today', 'jelenleg', 'jelen', 'napjainkig', 'heute', 'bis', 'aktuell', 'derzeit']);
const YEAR = /^(?:19|20)\d{2}$/;
/** Separators of a line's parts: " · " (and a bullet). */
const SEP = /\s+[·•]\s+/;
/** Between the start and the end of a date range. */
const RANGE = /\s+[-–—]\s+|\s*[–—]\s*/;

function fold(text: string): string {
  return text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

function wordsOf(text: string): string[] {
  return fold(text)
    .split(/[^\p{L}\p{N}]+/u)
    .filter((t) => t !== '');
}

function monthOf(word: string): number {
  if (/^\d{1,2}$/.test(word)) {
    const n = Number(word);
    return n >= 1 && n <= 12 ? n : 0;
  }
  if (word.length < 3 || word.length > 10) return 0;
  const index = MONTHS.findIndex((names) => names.some((name) => word.startsWith(name)));
  return index + 1;
}

/** A date as YYYY-MM or YYYY ("Mar 2021", "2021. márc.", "März 2021", "2021"), or null. */
export function readDate(text: string): string | null {
  let year = '';
  let month = 0;
  const words = wordsOf(text);
  if (words.length === 0) return null;
  for (const word of words) {
    if (YEAR.test(word) && year === '') year = word;
    else if (month === 0 && monthOf(word) > 0 && !YEAR.test(word)) month = monthOf(word);
    else return null;
  }
  if (year === '') return null;
  return month === 0 ? year : `${year}-${String(month).padStart(2, '0')}`;
}

function isPresent(text: string): boolean {
  const words = wordsOf(text);
  return words.length > 0 && words.every((w) => PRESENT.has(w));
}

export interface DateRange {
  start: string;
  /** Absent: until now (or a single date, `single`). */
  end?: string;
  single: boolean;
}

/**
 * A line of dates: "Feb 2023 - Present · 1 yr 10 mos", "2018. márc. – 2020. aug. · 2 év 6 hónap",
 * "Okt. 2016 – Feb. 2018", "2014 - 2016", or one date ("2016"); null for any other line.
 */
export function readRange(line: string): DateRange | null {
  const main = line.split(SEP)[0] ?? '';
  if (main.length > 60) return null;
  const halves = main.split(RANGE);
  if (halves.length > 2) return null;
  const start = readDate(halves[0] ?? '');
  if (start === null) return null;
  if (halves.length === 1) return { start, single: true };
  const endText = halves[1] ?? '';
  if (isPresent(endText)) return { start, single: false };
  const end = readDate(endText);
  return end === null ? null : { start, end, single: false };
}

const ISSUED = /^(?:issued(?: on)?|kiállítva|kiállítás dátuma|kiadva|ausgestellt(?: am)?)\s*[:：]?\s*/i;

/** The issue date of a certification line ("Issued May 2022 · Expires May 2025"), or null. */
export function readIssued(line: string): string | null {
  const main = line.split(SEP)[0] ?? '';
  if (!ISSUED.test(main)) return null;
  return readDate(main.replace(ISSUED, ''));
}

// ---- words of the page -----------------------------------------------------------------------

const EMPLOYMENT =
  /^(?:full[- ]time|part[- ]time|self[- ]employed|freelance|contract|internship|apprenticeship|seasonal|temporary|teljes munkaidős?|részmunkaidős?|önálló vállalkozó|szabadúszó|szerződéses|gyakornoki?|tanulószerződéses|szezonális|ideiglenes|vollzeit|teilzeit|selbstständig|freiberuflich|befristet|praktikum|ausbildung|saisonal)$/i;
/** "5 yrs 3 mos", "5 év 3 hónap", "5 J. 3 Mon.": a duration, not a place. */
const DURATION = /^\d+\s*(?:yrs?|years?|mos?|months?|év|hónap|hó|j\.|jahre?|mon\.|monate?)(?=\s|$)/i;
const WORKPLACE = /^(?:hybrid|remote|on-site|onsite|hibrid|távmunka|távoli|helyszíni|irodai|vor ort|homeoffice)$/i;
const GRADE = /^(?:grade|jegy|érdemjegy|minősítés|note|abschlussnote)\s*[:：]\s*/i;
const CREDENTIAL = /^(?:credential id|azonosító|hitelesítő azonosító|nachweis-id|zertifikats-id)\b/i;
const ASSOCIATED = /^(?:associated with|kapcsolódik|kapcsolódó|verbunden mit|in verbindung mit)\b/i;

function locationOf(line: string): string | undefined {
  const parts = line.split(SEP).filter((p) => !WORKPLACE.test(p) && !DURATION.test(p));
  const place = parts[0];
  if (place === undefined || EMPLOYMENT.test(place) || readRange(place) !== null) return undefined;
  return cleanLine(place, PROFILE_LIMITS.field) || undefined;
}

// ---- entries ---------------------------------------------------------------------------------

const ENTITY = '.pvs-entity';
const SUB_COMPONENTS = '.pvs-entity__sub-components';

/** The entries of a section: its outermost list items with text. */
function entries(root: Element): Element[] {
  const out: Element[] = [];
  for (const li of root.querySelectorAll('li')) {
    const outer = li.parentElement?.closest('li');
    if (outer !== null && outer !== undefined && root.contains(outer)) continue;
    if (li.closest(SUB_COMPONENTS) !== null && root.contains(li.closest(SUB_COMPONENTS))) continue;
    if (textLines(li).length > 0) out.push(li.querySelector(ENTITY) ?? li);
  }
  return out;
}

/** The entity's own sub-components (not those of an entity nested in it). */
function ownSubComponents(entity: Element): Element[] {
  return [...entity.querySelectorAll(SUB_COMPONENTS)].filter((sc) => sc.closest(ENTITY) === entity || !entity.matches(ENTITY));
}

/** The entity's own lines: its title, subtitle, dates and place, without its sub-components. */
function headerLines(entity: Element): string[] {
  return textLines(entity, (el) => el.matches(SUB_COMPONENTS));
}

/** Positions nested in a company's entry (several positions at one company). */
function nestedEntities(entity: Element): Element[] {
  const out: Element[] = [];
  for (const sc of ownSubComponents(entity)) {
    for (const inner of sc.querySelectorAll(ENTITY)) {
      if (inner.parentElement?.closest(ENTITY) === entity) out.push(inner);
    }
  }
  return out;
}

/** The description lines of an entry (bullet points and paragraphs), not those of nested entries. */
function descriptionLines(entity: Element): string[] {
  const out: string[] = [];
  for (const sc of ownSubComponents(entity)) {
    for (const block of sc.querySelectorAll('.inline-show-more-text')) {
      const owner = block.closest(ENTITY);
      if (owner !== entity && entity.matches(ENTITY)) continue;
      out.push(...textLines(block));
    }
  }
  return out.slice(0, PROFILE_LIMITS.lines);
}

/** The first link of an entry to another site (a credential, a project's page). */
function externalLink(entity: Element): string | undefined {
  for (const a of entity.querySelectorAll('a[href]')) {
    try {
      const url = new URL(a.getAttribute('href') ?? '', entity.ownerDocument.baseURI);
      const host = url.hostname.toLowerCase();
      if ((url.protocol === 'https:' || url.protocol === 'http:') && host !== 'linkedin.com' && !host.endsWith('.linkedin.com') &&
        url.href.length <= PROFILE_LIMITS.url && url.username === '' && url.password === '') {
        return url.href;
      }
    } catch {
      // Not an address.
    }
  }
  return undefined;
}

const field = (text: string | undefined, max: number = PROFILE_LIMITS.field): string | undefined => {
  if (text === undefined) return undefined;
  const value = cleanLine(text, max);
  return value === '' ? undefined : value;
};

interface Group {
  company: string;
  employment?: string;
  location?: string;
}

function readPosition(lines: readonly string[], description: string[], group?: Group): ProfilePosition | null {
  const d = lines.findIndex((l, i) => i > 0 && readRange(l) !== null);
  const range = d < 0 ? null : readRange(lines[d] ?? '');
  const title = field(lines[0]);
  if (range === null || title === undefined) return null;
  let company = group?.company;
  let employment = group?.employment;
  for (const line of lines.slice(1, d)) {
    for (const part of line.split(SEP)) {
      if (EMPLOYMENT.test(part)) employment = part;
      else if (!DURATION.test(part) && company === undefined) company = part;
    }
  }
  const after = lines[d + 1];
  const location = (after === undefined ? undefined : locationOf(after)) ?? group?.location;
  const name = field(company);
  if (name === undefined) return null;
  const position: ProfilePosition = { company: name, title, start: range.start, description_lines: description };
  const end = range.single ? undefined : range.end;
  if (end !== undefined) position.end = end;
  if (location !== undefined) position.location = location;
  const type = field(employment, PROFILE_LIMITS.employmentType);
  if (type !== undefined) position.employment_type = type;
  return position;
}

/** One entry of Experience: a position, or a company with several positions. */
function readExperience(entity: Element): { positions: ProfilePosition[]; skipped: number } {
  const lines = headerLines(entity);
  const nested = nestedEntities(entity);
  if (nested.length > 0 && !lines.some((l) => readRange(l) !== null)) {
    const company = field(lines[0]);
    if (company === undefined) return { positions: [], skipped: nested.length };
    const group: Group = { company };
    for (const line of lines.slice(1)) {
      for (const part of line.split(SEP)) {
        if (EMPLOYMENT.test(part)) group.employment = part;
        else if (!DURATION.test(part) && group.location === undefined) group.location = locationOf(part);
      }
    }
    const positions: ProfilePosition[] = [];
    let skipped = 0;
    for (const inner of nested) {
      const position = readPosition(headerLines(inner), descriptionLines(inner), group);
      if (position === null) skipped++;
      else positions.push(position);
    }
    return { positions, skipped };
  }
  const position = readPosition(lines, descriptionLines(entity));
  return position === null ? { positions: [], skipped: 1 } : { positions: [position], skipped: 0 };
}

function readEducation(entity: Element): ProfileEducation | null {
  const lines = headerLines(entity);
  const school = field(lines[0]);
  if (school === undefined) return null;
  const out: ProfileEducation = { school, description_lines: [] };
  const extra: string[] = [];
  let grade: string | undefined;
  let degreeRead = false;
  for (const line of lines.slice(1)) {
    const range = readRange(line);
    if (range !== null && out.start === undefined && out.end === undefined) {
      // One date is when the studies ended.
      if (range.single) out.end = range.start;
      else {
        out.start = range.start;
        if (range.end !== undefined) out.end = range.end;
      }
    } else if (GRADE.test(line) && grade === undefined) {
      grade = field(line.replace(GRADE, ''), PROFILE_LIMITS.grade);
    } else if (!degreeRead) {
      degreeRead = true;
      const [degree, ...rest] = line.split(/,\s+/);
      const name = field(degree);
      const area = field(rest.join(', '));
      if (name !== undefined) out.degree = name;
      if (area !== undefined) out.field = area;
    } else {
      extra.push(line);
    }
  }
  if (grade !== undefined) out.grade = grade;
  out.description_lines = [...extra, ...descriptionLines(entity)].slice(0, PROFILE_LIMITS.lines);
  return out;
}

function readCertification(entity: Element): ProfileCertification | null {
  const lines = headerLines(entity);
  const name = field(lines[0]);
  if (name === undefined) return null;
  const out: ProfileCertification = { name };
  for (const line of lines.slice(1)) {
    const issued = readIssued(line);
    if (issued !== null) {
      out.issued ??= issued;
    } else if (!CREDENTIAL.test(line) && out.issuer === undefined) {
      const issuer = field(line);
      if (issuer !== undefined) out.issuer = issuer;
    }
  }
  const url = externalLink(entity);
  if (url !== undefined) out.url = url;
  return out;
}

function readLanguage(entity: Element): ProfileLanguage | null {
  const [name, proficiency] = headerLines(entity);
  const language = field(name, PROFILE_LIMITS.language);
  if (language === undefined) return null;
  const out: ProfileLanguage = { language };
  const level = field(proficiency, PROFILE_LIMITS.proficiency);
  if (level !== undefined) out.proficiency_text = level;
  return out;
}

function readProject(entity: Element): ProfileProject | null {
  const lines = headerLines(entity);
  const name = field(lines[0]);
  if (name === undefined) return null;
  const out: ProfileProject = { name, description_lines: descriptionLines(entity) };
  for (const line of lines.slice(1)) {
    const range = readRange(line);
    if (range !== null && out.start === undefined) {
      out.start = range.start;
      if (!range.single && range.end !== undefined) out.end = range.end;
    } else if (!ASSOCIATED.test(line)) {
      // Another line of the header is part of its description.
      out.description_lines = [line, ...out.description_lines].slice(0, PROFILE_LIMITS.lines);
    }
  }
  const url = externalLink(entity);
  if (url !== undefined) out.url = url;
  return out;
}

// ---- sections and pages ----------------------------------------------------------------------

interface SectionResult {
  count: number;
  skipped: number;
}

function addSection(capture: ProfileCapture, section: ProfileListSection, root: Element): SectionResult {
  let skipped = 0;
  const cap = <T>(list: T[], item: T | null, max: number): void => {
    if (item === null || list.length >= max) skipped++;
    else list.push(item);
  };
  for (const entity of entries(root)) {
    switch (section) {
      case 'experience': {
        const { positions, skipped: missed } = readExperience(entity);
        skipped += missed;
        for (const position of positions) cap(capture.experience, position, PROFILE_LIMITS.experience);
        break;
      }
      case 'education':
        cap(capture.education, readEducation(entity), PROFILE_LIMITS.education);
        break;
      case 'skills':
        cap(capture.skills, field(headerLines(entity)[0], PROFILE_LIMITS.skill) ?? null, PROFILE_LIMITS.skills);
        break;
      case 'certifications':
        cap(capture.certifications, readCertification(entity), PROFILE_LIMITS.certifications);
        break;
      case 'languages':
        cap(capture.languages, readLanguage(entity), PROFILE_LIMITS.languages);
        break;
      case 'projects':
        cap(capture.projects, readProject(entity), PROFILE_LIMITS.projects);
        break;
    }
  }
  const count = section === 'skills' ? capture.skills.length : capture[section].length;
  return { count, skipped };
}

function sectionRoot(doc: Document, anchors: readonly string[]): Element | null {
  for (const id of anchors) {
    const anchor = doc.getElementById(id);
    if (anchor !== null) return anchor.closest('section') ?? anchor.parentElement;
  }
  return null;
}

function readIntro(doc: Document, capture: ProfileCapture): boolean {
  const main = doc.querySelector('main') ?? doc.body;
  const h1 = main.querySelector('h1');
  if (h1 === null) return false;
  const card = h1.closest('section') ?? main;
  const name = field(textLines(h1).join(' '), PROFILE_LIMITS.name);
  const headline = field(textLines(card.querySelector('.text-body-medium') ?? doc.createElement('div')).join(' '), PROFILE_LIMITS.headline);
  const placeEl = card.querySelector('.text-body-small.inline.t-black--light.break-words, .pv-text-details__left-panel .text-body-small');
  const location = placeEl === null ? undefined : field(textLines(placeEl).join(' '), PROFILE_LIMITS.location);
  if (name !== undefined) capture.name = name;
  if (headline !== undefined) capture.headline = headline;
  if (location !== undefined) capture.location = location;
  return name !== undefined || headline !== undefined || location !== undefined;
}

function readAbout(root: Element): string | undefined {
  const blocks = root.querySelectorAll('.inline-show-more-text');
  const lines = blocks.length > 0 ? [...blocks].flatMap((b) => textLines(b)) : textLines(root, (el) => /^H[1-6]$/i.test(el.tagName));
  const about = cleanText(lines.join('\n'), PROFILE_LIMITS.about);
  return about === '' ? undefined : about;
}

/**
 * Reads the profile page or "Show all" page the document shows; null when it is none. Never
 * throws.
 */
export function readProfile(doc: Document, href: string): ProfileRead | null {
  try {
    const page = profilePageOf(href);
    if (page === null) return null;
    const capture = emptyCapture(page.profileUrl);
    const captured: ProfileSection[] = [];
    const truncated: ProfileSection[] = [];
    const skipped: Partial<Record<ProfileSection, number>> = {};
    const note = (section: ProfileListSection, result: SectionResult): void => {
      captured.push(section);
      if (result.skipped > 0) skipped[section] = result.skipped;
    };

    if (page.kind === 'main') {
      if (readIntro(doc, capture)) captured.push('intro');
      const aboutRoot = sectionRoot(doc, ANCHORS.about);
      if (aboutRoot !== null) {
        const about = readAbout(aboutRoot);
        if (about !== undefined) capture.about = about;
        captured.push('about');
      }
      for (const section of ['experience', 'education', 'skills', 'certifications', 'languages', 'projects'] as const) {
        const root = sectionRoot(doc, ANCHORS[section]);
        if (root === null) continue;
        note(section, addSection(capture, section, root));
        if (root.querySelector(`a[href*="/details/${section}"]`) !== null) truncated.push(section);
      }
    } else {
      const root = doc.querySelector('main') ?? doc.body;
      note(page.kind, addSection(capture, page.kind, root));
    }
    capture.captured_sections = captured;
    return { page: page.kind, capture, truncated, skipped };
  } catch {
    return null;
  }
}
