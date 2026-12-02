import type { Schemas } from '@/shared/api/client';

export type Tailoring = Schemas['Tailoring'];
export type TailoringSummary = Schemas['TailoringSummary'];
export type TailoringStatus = Schemas['TailoringStatus'];
export type CvDocument = Schemas['CvDocument'];
export type CvTemplateId = Schemas['CvTemplateId'];
export type CoverLetter = Schemas['CoverLetter'];
export type CoverLetterContent = Schemas['CoverLetterContent'];
export type HonestyFinding = Schemas['HonestyFinding'];
export type HonestyRule = Schemas['HonestyRule'];
export type CoverLetterTone = Schemas['CoverLetterTone'];
export type CoverLetterLength = Schemas['CoverLetterLength'];

/** The languages a CV can be tailored into (names come from Intl in the interface language). */
export const tailoringLanguages = ['en', 'hu', 'de', 'fr', 'es', 'it', 'nl', 'pt', 'pl'] as const;
export const templateIds: readonly CvTemplateId[] = ['ats_classic', 'modern_two_column', 'compact'];
export const targetPageOptions = [1, 2, 3, 4] as const;
export const defaultTargetPages = 2;
export const tones: readonly CoverLetterTone[] = ['formal', 'friendly', 'concise'];
export const lengths: readonly CoverLetterLength[] = ['short', 'medium'];

/** A status that the background job has not finished yet. */
export function isWorking(status: TailoringStatus | undefined): boolean {
  return status === 'pending' || status === 'running';
}

/** The address of a tailoring's page. */
export function tailoringPath(id: string): string {
  return `/tailoring?id=${encodeURIComponent(id)}`;
}

/** The address of a listing's page (the jobs feature's address, not its code). */
export function listingPath(id: string): string {
  return `/jobs?listing=${encodeURIComponent(id)}`;
}

/** The sections whose items the editor shows, in the CV's default order. */
export const itemSections = [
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
export type ItemSection = (typeof itemSections)[number];

export type Item = { id: string } & Record<string, unknown>;

/** The editable text fields of a section's items: a text, a list (one entry per line) or keywords. */
export type FieldKind = 'text' | 'lines' | 'keywords';
export type FieldName = 'summary' | 'description' | 'highlights' | 'keywords';
export const editableFields: Record<ItemSection, readonly { name: FieldName; kind: FieldKind }[]> = {
  work: [
    { name: 'summary', kind: 'text' },
    { name: 'highlights', kind: 'lines' },
  ],
  education: [{ name: 'highlights', kind: 'lines' }],
  skills: [{ name: 'keywords', kind: 'keywords' }],
  projects: [
    { name: 'description', kind: 'text' },
    { name: 'highlights', kind: 'lines' },
  ],
  certifications: [],
  languages: [],
  awards: [{ name: 'summary', kind: 'text' }],
  publications: [{ name: 'summary', kind: 'text' }],
  volunteer: [
    { name: 'summary', kind: 'text' },
    { name: 'highlights', kind: 'lines' },
  ],
  interests: [],
};

export function sectionItems(doc: CvDocument, section: ItemSection): Item[] {
  return doc[section];
}

export function withSectionItems(doc: CvDocument, section: ItemSection, next: Item[]): CvDocument {
  return { ...doc, [section]: next };
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function list(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((v): v is string => typeof v === 'string') : [];
}

/** The one-line name of an item (as the CV shows it: title, then where). */
export function itemLabel(section: ItemSection | 'custom', item: Item): string {
  const parts = (...values: unknown[]) =>
    values
      .map(text)
      .filter((v) => v !== '')
      .join(', ');
  switch (section) {
    case 'work':
      return parts(item['position'], item['company']);
    case 'education':
      return parts(item['study_type'], item['area'], item['institution']);
    case 'volunteer':
      return parts(item['position'], item['organization']);
    case 'awards':
      return parts(item['title'], item['awarder']);
    case 'publications':
      return parts(item['name'], item['publisher']);
    case 'languages':
      return parts(item['language'], item['fluency']);
    case 'custom':
      return parts(item['title'], item['subtitle']);
    default:
      return parts(item['name'], item['issuer']);
  }
}

/** All the text of an item that a tailoring may rephrase, for comparing. */
export function itemText(section: ItemSection | 'custom', item: Item): string {
  const fields: readonly string[] = section === 'custom' ? ['description', 'highlights'] : editableFields[section].map((f) => f.name);
  const out: string[] = [];
  for (const name of fields) {
    const value = item[name];
    if (Array.isArray(value)) out.push(...list(value));
    else if (text(value) !== '') out.push(text(value));
  }
  return out.join('\n');
}

/** Finds the item with this id anywhere in a document (custom sections included). */
export function findItem(doc: CvDocument, id: string): { section: ItemSection | 'custom'; item: Item } | null {
  for (const section of itemSections) {
    const found = sectionItems(doc, section).find((i) => i.id === id);
    if (found) return { section, item: found };
  }
  for (const cs of doc.custom_sections) {
    const found = (cs.items as unknown as Item[]).find((i) => i.id === id);
    if (found) return { section: 'custom', item: found };
  }
  return null;
}

/**
 * The editor's view of a section: the tailored CV's items in their order, then the main CV's
 * items it leaves out (in the main CV's order), each with whether it is shown.
 */
export function editorRows(source: CvDocument, doc: CvDocument, section: ItemSection): { item: Item; shown: boolean }[] {
  const shown = sectionItems(doc, section);
  const ids = new Set(shown.map((i) => i.id));
  const hidden = sectionItems(source, section).filter((i) => !ids.has(i.id));
  return [...shown.map((item) => ({ item, shown: true })), ...hidden.map((item) => ({ item, shown: false }))];
}

/** Shows (puts back, after the shown items) or hides a main CV item in the tailored CV. */
export function setShown(source: CvDocument, doc: CvDocument, section: ItemSection, id: string, shown: boolean): CvDocument {
  const current = sectionItems(doc, section);
  if (!shown) return withSectionItems(doc, section, current.filter((i) => i.id !== id));
  if (current.some((i) => i.id === id)) return doc;
  const item = sectionItems(source, section).find((i) => i.id === id);
  return item ? withSectionItems(doc, section, [...current, item]) : doc;
}

/** Moves a shown item up (-1) or down (+1). */
export function moveItem(doc: CvDocument, section: ItemSection, id: string, delta: number): CvDocument {
  const current = [...sectionItems(doc, section)];
  const from = current.findIndex((i) => i.id === id);
  const to = from + delta;
  if (from < 0 || to < 0 || to >= current.length) return doc;
  const [moved] = current.splice(from, 1);
  if (moved) current.splice(to, 0, moved);
  return withSectionItems(doc, section, current);
}

/** Sets one editable field of an item from the editor's text. */
export function setField(doc: CvDocument, section: ItemSection, id: string, field: FieldName, kind: FieldKind, value: string): CvDocument {
  const next = sectionItems(doc, section).map((i) => (i.id === id ? { ...i, [field]: fromInput(kind, value) } : i));
  return withSectionItems(doc, section, next);
}

/** A field's value as the editor shows it. */
export function toInput(kind: FieldKind, value: unknown): string {
  if (kind === 'text') return text(value);
  return list(value).join(kind === 'keywords' ? ', ' : '\n');
}

/** An editor's text as the field's value: lines and keywords without empty entries. */
export function fromInput(kind: FieldKind, value: string): string | string[] {
  if (kind === 'text') return value;
  const parts = kind === 'keywords' ? value.split(',') : value.split('\n');
  return parts.map((p) => p.trim()).filter((p) => p !== '');
}

/** One piece of a word-by-word comparison. */
export interface DiffPart {
  kind: 'same' | 'added' | 'removed';
  text: string;
}

/**
 * Compares two texts word by word (longest common subsequence of words; the white space after a
 * word stays with it), for showing what a tailoring rephrased.
 */
export function wordDiff(before: string, after: string): DiffPart[] {
  const a = before.split(/(?<=\s)/).filter((w) => w !== '');
  const b = after.split(/(?<=\s)/).filter((w) => w !== '');
  const same = (x: string | undefined, y: string | undefined) => (x ?? '').trim() === (y ?? '').trim();
  const n = a.length;
  const m = b.length;
  const lcs: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0));
  const at = (i: number, j: number) => lcs[i]?.[j] ?? 0;
  for (let i = n - 1; i >= 0; i--) {
    const row = lcs[i];
    if (!row) continue;
    for (let j = m - 1; j >= 0; j--) {
      row[j] = same(a[i], b[j]) ? at(i + 1, j + 1) + 1 : Math.max(at(i + 1, j), at(i, j + 1));
    }
  }
  const out: DiffPart[] = [];
  const push = (kind: DiffPart['kind'], word: string) => {
    const last = out[out.length - 1];
    if (last?.kind === kind) last.text += word;
    else out.push({ kind, text: word });
  };
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (same(a[i], b[j])) {
      push('same', b[j] ?? '');
      i++;
      j++;
    } else if (at(i + 1, j) >= at(i, j + 1)) {
      push('removed', a[i] ?? '');
      i++;
    } else {
      push('added', b[j] ?? '');
      j++;
    }
  }
  for (; i < n; i++) push('removed', a[i] ?? '');
  for (; j < m; j++) push('added', b[j] ?? '');
  return out;
}

/** The file name of a Content-Disposition header: filename* (UTF-8) first, then filename. */
export function filenameFrom(header: string | null): string | null {
  if (!header) return null;
  const star = /filename\*=UTF-8''([^;]+)/i.exec(header);
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1]);
    } catch {
      // fall back to the plain name
    }
  }
  const plain = /filename="([^"]+)"/i.exec(header);
  return plain?.[1] ?? null;
}

/** A letter's paragraphs as one text (a blank line between them), and back. */
export function paragraphsToText(paragraphs: readonly string[]): string {
  return paragraphs.join('\n\n');
}

export function textToParagraphs(value: string): string[] {
  return value
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter((p) => p !== '');
}
