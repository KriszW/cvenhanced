// The owner's LinkedIn profile as the extension reads it (D-06, D-30): from the content script,
// which reads one page of the profile when the panel asks, through the service worker, which
// collects the sections of the pages the owner opened in this browser session (the profile and
// its "Show all" pages), to the backend's POST /api/v1/cv/imports/profile, which accepts exactly
// this shape (the contract's ProfileCapture). Documented in docs/design.md ("Browser extension",
// "Importing the owner's profile").
import { cleanLine, cleanText, isHttpUrl } from './listing';

export const PROFILE_SECTIONS = ['intro', 'about', 'experience', 'education', 'skills', 'certifications', 'languages', 'projects'] as const;
/** A section of a profile; `intro` is the name, headline and location at the top. */
export type ProfileSection = (typeof PROFILE_SECTIONS)[number];

/** The sections that have a "Show all" page of their own (`/in/<handle>/details/<section>/`). */
export const PROFILE_LIST_SECTIONS = ['experience', 'education', 'skills', 'certifications', 'languages', 'projects'] as const;
export type ProfileListSection = (typeof PROFILE_LIST_SECTIONS)[number];

/** The page of a profile a tab shows: the profile itself, or one section's "Show all" page. */
export type ProfilePageKind = 'main' | ProfileListSection;

export interface ProfilePosition {
  company: string;
  title: string;
  location?: string;
  /** As the page writes it ("Full-time", "Teljes munkaidő", "Vollzeit"). */
  employment_type?: string;
  /** YYYY-MM or YYYY; the page's own words where they could not be read. */
  start: string;
  /** Absent: the current position. */
  end?: string;
  /** The description, one line or bullet point each, as the page shows it. */
  description_lines: string[];
}

export interface ProfileEducation {
  school: string;
  degree?: string;
  field?: string;
  start?: string;
  end?: string;
  grade?: string;
  description_lines: string[];
}

export interface ProfileCertification {
  name: string;
  issuer?: string;
  /** YYYY-MM or YYYY. */
  issued?: string;
  /** The credential's address (http or https). */
  url?: string;
}

export interface ProfileLanguage {
  language: string;
  /** The level in the page's words ("Full professional proficiency"). */
  proficiency_text?: string;
}

export interface ProfileProject {
  name: string;
  start?: string;
  end?: string;
  url?: string;
  description_lines: string[];
}

export interface ProfileCapture {
  /** https://www.linkedin.com/in/<handle>/ */
  profile_url: string;
  name?: string;
  headline?: string;
  location?: string;
  about?: string;
  /** Grouped positions (several at one company) come one by one, each with the company. */
  experience: ProfilePosition[];
  education: ProfileEducation[];
  skills: string[];
  certifications: ProfileCertification[];
  languages: ProfileLanguage[];
  projects: ProfileProject[];
  /** The sections that were read (a section read but empty has no entries). */
  captured_sections: ProfileSection[];
}

/** The contract's limits (service/api/openapi.yaml, ProfileCapture). */
export const PROFILE_LIMITS = {
  profileUrl: 200,
  name: 200,
  headline: 300,
  location: 300,
  about: 5_000,
  field: 300,
  employmentType: 100,
  grade: 100,
  language: 100,
  proficiency: 200,
  skill: 200,
  date: 40,
  line: 2_000,
  lines: 50,
  url: 2_048,
  experience: 100,
  education: 50,
  skills: 200,
  certifications: 100,
  languages: 50,
  projects: 50,
} as const;

/** What one page of a profile gave (content script → worker). */
export interface ProfileRead {
  page: ProfilePageKind;
  /** The page's sections only; `captured_sections` names them. */
  capture: ProfileCapture;
  /** Sections the page shows only in part: "Show all" leads to the rest. */
  truncated: ProfileSection[];
  /** Entries per section the page showed but that could not be read (a position without dates). */
  skipped: Partial<Record<ProfileSection, number>>;
}

/** Where the worker's copy of a section came from. */
export interface SectionSource {
  from: 'main' | 'details';
  truncated: boolean;
  skipped: number;
}

/** A profile collected over the pages read in this browser session (chrome.storage.session). */
export interface CollectedProfile {
  capture: ProfileCapture;
  sources: Partial<Record<ProfileSection, SectionSource>>;
  updatedAt: number;
  /** The import the last "Send to CVEnhanced" created. */
  sent: { importId: string; backendUrl: string; at: number } | null;
}

const HANDLE = /^[^/?#\s]{1,100}$/;

/**
 * The profile an address belongs to: `https://www.linkedin.com/in/<handle>/` and which page of it
 * this is (the profile, or one section's "Show all" page), or null for any other page. Only
 * https on linkedin.com or one of its country subdomains.
 */
export function profilePageOf(href: string): { profileUrl: string; kind: ProfilePageKind } | null {
  let url: URL;
  try {
    url = new URL(href);
  } catch {
    return null;
  }
  const host = url.hostname.toLowerCase();
  if (url.protocol !== 'https:' || (host !== 'linkedin.com' && !host.endsWith('.linkedin.com'))) return null;
  const parts = url.pathname.split('/').filter((p) => p !== '');
  if (parts[0] !== 'in' || parts[1] === undefined || !HANDLE.test(parts[1])) return null;
  const profileUrl = `https://www.linkedin.com/in/${parts[1].toLowerCase()}/`;
  if (parts.length === 2) return { profileUrl, kind: 'main' };
  const section = parts[3];
  if (parts[2] === 'details' && parts.length === 4 && isListSection(section)) return { profileUrl, kind: section };
  return null;
}

function isListSection(value: unknown): value is ProfileListSection {
  return typeof value === 'string' && (PROFILE_LIST_SECTIONS as readonly string[]).includes(value);
}

function isSection(value: unknown): value is ProfileSection {
  return typeof value === 'string' && (PROFILE_SECTIONS as readonly string[]).includes(value);
}

export function isProfilePageKind(value: unknown): value is ProfilePageKind {
  return value === 'main' || isListSection(value);
}

// ---- validation -----------------------------------------------------------------------------

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function onlyKeys(value: Record<string, unknown>, keys: readonly string[]): boolean {
  return Object.keys(value).every((key) => keys.includes(key));
}

/** A cleaned one-line string (undefined when absent or empty), or null when it is not a string. */
function line(value: unknown, max: number): string | undefined | null {
  if (value === undefined) return undefined;
  if (typeof value !== 'string') return null;
  const text = cleanLine(value, max);
  return text === '' ? undefined : text;
}

function required(value: unknown, max: number): string | null {
  const text = line(value, max);
  return text === undefined ? null : text;
}

function url(value: unknown): string | undefined | null {
  if (value === undefined) return undefined;
  if (typeof value !== 'string' || value.length > PROFILE_LIMITS.url || !isHttpUrl(value)) return null;
  return value;
}

function lines(value: unknown): string[] | null {
  if (!Array.isArray(value) || value.length > PROFILE_LIMITS.lines) return null;
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== 'string') return null;
    const text = cleanLine(item, PROFILE_LIMITS.line);
    if (text !== '') out.push(text);
  }
  return out;
}

/** Sets the optional one-line fields present in raw (cleaned); false when one has the wrong type. */
function optionalFields<T extends object>(target: T, raw: Record<string, unknown>, fields: Partial<Record<keyof T & string, number>>): boolean {
  for (const [key, max] of Object.entries(fields) as [keyof T & string, number][]) {
    const value = line(raw[key], max);
    if (value === null) return false;
    if (value !== undefined) (target as Record<string, unknown>)[key] = value;
  }
  return true;
}

function list<T>(value: unknown, max: number, item: (raw: Record<string, unknown>) => T | null): T[] | null {
  if (!Array.isArray(value) || value.length > max) return null;
  const out: T[] = [];
  for (const raw of value) {
    if (!isRecord(raw)) return null;
    const parsed = item(raw);
    if (parsed === null) return null;
    out.push(parsed);
  }
  return out;
}

const D = PROFILE_LIMITS.date;

function position(raw: Record<string, unknown>): ProfilePosition | null {
  if (!onlyKeys(raw, ['company', 'title', 'location', 'employment_type', 'start', 'end', 'description_lines'])) return null;
  const company = required(raw.company, PROFILE_LIMITS.field);
  const title = required(raw.title, PROFILE_LIMITS.field);
  const start = required(raw.start, D);
  const description = lines(raw.description_lines);
  if (company === null || title === null || start === null || description === null) return null;
  const out: ProfilePosition = { company, title, start, description_lines: description };
  return optionalFields(out, raw, { location: PROFILE_LIMITS.field, employment_type: PROFILE_LIMITS.employmentType, end: D }) ? out : null;
}

function education(raw: Record<string, unknown>): ProfileEducation | null {
  if (!onlyKeys(raw, ['school', 'degree', 'field', 'start', 'end', 'grade', 'description_lines'])) return null;
  const school = required(raw.school, PROFILE_LIMITS.field);
  const description = lines(raw.description_lines);
  if (school === null || description === null) return null;
  const out: ProfileEducation = { school, description_lines: description };
  const fields = { degree: PROFILE_LIMITS.field, field: PROFILE_LIMITS.field, start: D, end: D, grade: PROFILE_LIMITS.grade };
  return optionalFields(out, raw, fields) ? out : null;
}

function certification(raw: Record<string, unknown>): ProfileCertification | null {
  if (!onlyKeys(raw, ['name', 'issuer', 'issued', 'url'])) return null;
  const name = required(raw.name, PROFILE_LIMITS.field);
  const link = url(raw.url);
  if (name === null || link === null) return null;
  const out: ProfileCertification = { name };
  if (link !== undefined) out.url = link;
  return optionalFields(out, raw, { issuer: PROFILE_LIMITS.field, issued: D }) ? out : null;
}

function language(raw: Record<string, unknown>): ProfileLanguage | null {
  if (!onlyKeys(raw, ['language', 'proficiency_text'])) return null;
  const name = required(raw.language, PROFILE_LIMITS.language);
  if (name === null) return null;
  const out: ProfileLanguage = { language: name };
  return optionalFields(out, raw, { proficiency_text: PROFILE_LIMITS.proficiency }) ? out : null;
}

function project(raw: Record<string, unknown>): ProfileProject | null {
  if (!onlyKeys(raw, ['name', 'start', 'end', 'url', 'description_lines'])) return null;
  const name = required(raw.name, PROFILE_LIMITS.field);
  const link = url(raw.url);
  const description = lines(raw.description_lines);
  if (name === null || link === null || description === null) return null;
  const out: ProfileProject = { name, description_lines: description };
  if (link !== undefined) out.url = link;
  return optionalFields(out, raw, { start: D, end: D }) ? out : null;
}

const CAPTURE_KEYS = [
  'profile_url',
  'name',
  'headline',
  'location',
  'about',
  'experience',
  'education',
  'skills',
  'certifications',
  'languages',
  'projects',
  'captured_sections',
] as const;

/**
 * Checks a profile capture that arrived from another context (the content script, storage) and
 * returns a cleaned copy: text trimmed and capped, empty optional fields and empty lines dropped.
 * Returns null on an unknown key, a wrong type, a list over its limit, an address that is not a
 * profile's, or a required field left empty.
 */
export function parseProfileCapture(raw: unknown): ProfileCapture | null {
  if (!isRecord(raw) || !onlyKeys(raw, CAPTURE_KEYS)) return null;
  if (typeof raw.profile_url !== 'string' || raw.profile_url.length > PROFILE_LIMITS.profileUrl) return null;
  const page = profilePageOf(raw.profile_url);
  if (page?.kind !== 'main' || page.profileUrl !== raw.profile_url) return null;

  const experience = list(raw.experience, PROFILE_LIMITS.experience, position);
  const schools = list(raw.education, PROFILE_LIMITS.education, education);
  const certifications = list(raw.certifications, PROFILE_LIMITS.certifications, certification);
  const languages = list(raw.languages, PROFILE_LIMITS.languages, language);
  const projects = list(raw.projects, PROFILE_LIMITS.projects, project);
  if (experience === null || schools === null || certifications === null || languages === null || projects === null) return null;
  if (!Array.isArray(raw.skills) || raw.skills.length > PROFILE_LIMITS.skills) return null;
  const skills: string[] = [];
  for (const skill of raw.skills) {
    if (typeof skill !== 'string') return null;
    const text = cleanLine(skill, PROFILE_LIMITS.skill);
    if (text !== '') skills.push(text);
  }
  const sections = raw.captured_sections;
  if (!Array.isArray(sections) || !sections.every(isSection) || new Set(sections).size !== sections.length) return null;

  const capture: ProfileCapture = {
    profile_url: raw.profile_url,
    experience,
    education: schools,
    skills,
    certifications,
    languages,
    projects,
    captured_sections: PROFILE_SECTIONS.filter((s) => sections.includes(s)),
  };
  if (!optionalFields(capture, raw, { name: PROFILE_LIMITS.name, headline: PROFILE_LIMITS.headline, location: PROFILE_LIMITS.location })) {
    return null;
  }
  if (raw.about !== undefined) {
    if (typeof raw.about !== 'string') return null;
    const about = cleanText(raw.about, PROFILE_LIMITS.about);
    if (about !== '') capture.about = about;
  }
  return capture;
}

/** Checks a page's reading from the content script; null when anything is off. */
export function parseProfileRead(raw: unknown): ProfileRead | null {
  if (!isRecord(raw) || !onlyKeys(raw, ['page', 'capture', 'truncated', 'skipped'])) return null;
  if (!isProfilePageKind(raw.page)) return null;
  const capture = parseProfileCapture(raw.capture);
  if (capture === null) return null;
  const { truncated, skipped } = raw;
  if (!Array.isArray(truncated) || !truncated.every(isSection)) return null;
  if (!isRecord(skipped)) return null;
  const counts: Partial<Record<ProfileSection, number>> = {};
  for (const [key, value] of Object.entries(skipped)) {
    if (!isSection(key) || typeof value !== 'number' || !Number.isInteger(value) || value < 0 || value > 10_000) return null;
    counts[key] = value;
  }
  return { page: raw.page, capture, truncated: [...new Set(truncated)], skipped: counts };
}

// ---- collecting ------------------------------------------------------------------------------

/** An empty capture of a profile. */
export function emptyCapture(profileUrl: string): ProfileCapture {
  return { profile_url: profileUrl, experience: [], education: [], skills: [], certifications: [], languages: [], projects: [], captured_sections: [] };
}

/** How many entries a section of a capture has (intro and about: 1 when read). */
export function sectionCount(capture: ProfileCapture, section: ProfileSection): number {
  switch (section) {
    case 'intro':
      return capture.name !== undefined || capture.headline !== undefined || capture.location !== undefined ? 1 : 0;
    case 'about':
      return capture.about === undefined ? 0 : 1;
    default:
      return capture[section].length;
  }
}

function copySection(to: ProfileCapture, from: ProfileCapture, section: ProfileSection): void {
  switch (section) {
    case 'intro':
      for (const key of ['name', 'headline', 'location'] as const) {
        const value = from[key];
        if (value === undefined) Reflect.deleteProperty(to, key);
        else to[key] = value;
      }
      return;
    case 'about':
      if (from.about === undefined) Reflect.deleteProperty(to, 'about');
      else to.about = from.about;
      return;
    case 'experience':
      to.experience = from.experience;
      return;
    case 'education':
      to.education = from.education;
      return;
    case 'skills':
      to.skills = from.skills;
      return;
    case 'certifications':
      to.certifications = from.certifications;
      return;
    case 'languages':
      to.languages = from.languages;
      return;
    case 'projects':
      to.projects = from.projects;
      return;
  }
}

/**
 * Adds one page's reading to what was collected of the profile. A "Show all" page holds the whole
 * section, so it replaces what the profile page gave; the profile page never replaces a section
 * read from its "Show all" page. Reading a page again replaces what it gave before.
 */
export function mergeProfileRead(collected: CollectedProfile | undefined, read: ProfileRead, now: number): CollectedProfile {
  const base = collected?.capture.profile_url === read.capture.profile_url ? collected : undefined;
  const capture: ProfileCapture = structuredClone(base?.capture ?? emptyCapture(read.capture.profile_url));
  const sources = { ...(base?.sources ?? {}) };
  const from = read.page === 'main' ? 'main' : 'details';
  for (const section of read.capture.captured_sections) {
    if (from === 'main' && sources[section]?.from === 'details') continue;
    copySection(capture, read.capture, section);
    sources[section] = { from, truncated: read.truncated.includes(section), skipped: read.skipped[section] ?? 0 };
  }
  capture.captured_sections = PROFILE_SECTIONS.filter((s) => sources[s] !== undefined);
  return { capture, sources, updatedAt: now, sent: base?.sent ?? null };
}
