import type { CvDocument, ImportFlag } from './queries';

/** The CV's list sections, in the default order (the outline shows them so). */
export const listSections = [
  'work',
  'education',
  'skills',
  'projects',
  'certifications',
  'languages',
  'awards',
  'publications',
  'volunteer',
  'interests',
] as const;
export type ListSection = (typeof listSections)[number];

/** Sections a flag can name: the list sections, the personal details, and what the CV has no place for. */
export type FlagSection = ListSection | 'basics' | 'references' | 'custom';

function isListSection(s: string): s is ListSection {
  return (listSections as readonly string[]).includes(s);
}

/** Where a flag's path points: its section and, for an item kept in the draft, its index. */
export function flagTarget(path: string): { section: FlagSection; index: number | null } {
  const [section = '', index] = path.replace(/^\//, '').split('/');
  const known: FlagSection = isListSection(section) || section === 'basics' || section === 'references' ? section : 'custom';
  const n = index !== undefined && /^\d+$/.test(index) ? Number(index) : null;
  return { section: known, index: known === 'basics' ? null : n };
}

export interface ItemRef {
  id: string;
}

/** The items of a list section. */
export function sectionItems(doc: CvDocument, section: ListSection): readonly ItemRef[] {
  return doc[section];
}

/** Ids of draft items a kept flag points into ("check this"), and whether one is about the basics. */
export function flaggedItems(doc: CvDocument, flags: readonly ImportFlag[]): { ids: Set<string>; basics: boolean } {
  const ids = new Set<string>();
  let basics = false;
  for (const flag of flags) {
    if (flag.action !== 'kept') continue;
    const { section, index } = flagTarget(flag.path);
    if (section === 'basics') {
      basics = true;
      continue;
    }
    if (!isListSection(section) || index === null) continue;
    const item = sectionItems(doc, section)[index];
    if (item) ids.add(item.id);
  }
  return { ids, basics };
}

/** How many items a document has in its list sections. */
export function countItems(doc: CvDocument): number {
  return listSections.reduce((n, s) => n + doc[s].length, 0);
}

/**
 * A CV date (YYYY-MM or YYYY-MM-DD) in the interface language: month and year, or the day. Dates
 * are calendar values, so they are formatted in UTC and never shift.
 */
export function formatCvDate(value: string | undefined, locale: string): string {
  if (!value) return '';
  const m = /^(\d{4})-(\d{2})(?:-(\d{2}))?$/.exec(value);
  if (!m) return value;
  const date = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, m[3] ? Number(m[3]) : 1));
  const options: Intl.DateTimeFormatOptions = m[3]
    ? { dateStyle: 'medium', timeZone: 'UTC' }
    : { year: 'numeric', month: 'short', timeZone: 'UTC' };
  return new Intl.DateTimeFormat(locale, options).format(date);
}

/** The size of a file in the interface language (kB, MB). */
export function formatBytes(bytes: number, locale: string): string {
  const unit = bytes >= 1_000_000 ? 'megabyte' : 'kilobyte';
  const value = bytes >= 1_000_000 ? bytes / 1_000_000 : Math.max(1, Math.round(bytes / 1000));
  return new Intl.NumberFormat(locale, { style: 'unit', unit, maximumFractionDigits: 1 }).format(value);
}

/** The largest file an import takes (10 MB, as the API). */
export const maxImportBytes = 10_000_000;
