import type { Schemas } from '@/shared/api/client';

export type CvDocument = Schemas['CvDocument'];
export type CvLayout = Schemas['CvLayout'];
export type CvTemplateId = Schemas['CvTemplateId'];
export type CvAccent = Schemas['CvAccent'];
export type SectionKey = Schemas['CvSectionKey'];

/** The standard sections in the backend's default order. */
export const standardSections = [
  'summary',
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
export type StandardSection = (typeof standardSections)[number];

/** The sections that are lists of items. */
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

export const templateIds: readonly CvTemplateId[] = ['ats_classic', 'modern_two_column', 'compact'];
export const accents: readonly CvAccent[] = ['slate', 'blue', 'teal', 'green', 'burgundy', 'plum'];
export const fluencies = ['A1', 'A2', 'B1', 'B2', 'C1', 'C2', 'native'] as const;
export const employmentTypes = [
  'full_time',
  'part_time',
  'contract',
  'freelance',
  'internship',
  'apprenticeship',
  'temporary',
] as const;
/** The largest photo the backend takes (2 MiB). */
export const maxPhotoBytes = 2 * 1024 * 1024;

/** CV languages the editor offers (the backend has headings for en, hu, de; others get English ones). */
export const cvLanguages = ['en', 'hu', 'de', 'fr', 'es', 'it', 'nl', 'pt', 'pl'] as const;

/** Any item of a list section: an id and its fields. */
export type CvItem = { id: string } & Record<string, unknown>;

/** A UUIDv7 (time-ordered), the id format of every item (the backend checks ids are unique). */
export function uuidv7(now: number = Date.now()): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  let ms = now;
  for (let i = 5; i >= 0; i--) {
    bytes[i] = ms % 256;
    ms = Math.floor(ms / 256);
  }
  bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x70;
  bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

/** A new, empty item of a list section (required lists present, so it is the contract's shape). */
export function newItem(section: ListSection): CvItem {
  const id = uuidv7();
  switch (section) {
    case 'work':
      return { id, company: '', position: '', start_date: '', highlights: [], keywords: [] };
    case 'education':
      return { id, institution: '', courses: [], highlights: [] };
    case 'skills':
      return { id, name: '', keywords: [] };
    case 'projects':
      return { id, name: '', highlights: [], keywords: [] };
    case 'certifications':
      return { id, name: '' };
    case 'languages':
      return { id, language: '', fluency: 'B2' };
    case 'awards':
      return { id, title: '' };
    case 'publications':
      return { id, name: '' };
    case 'volunteer':
      return { id, organization: '', highlights: [] };
    case 'interests':
      return { id, name: '', keywords: [] };
  }
}

export function newCustomSection(): Schemas['CvCustomSection'] {
  return { id: uuidv7(), title: '', items: [] };
}

export function newCustomItem(): Schemas['CvCustomItem'] {
  return { id: uuidv7(), title: '', highlights: [] };
}

export function items(doc: CvDocument, section: ListSection): CvItem[] {
  return doc[section];
}

export function withItems(doc: CvDocument, section: ListSection, next: CvItem[]): CvDocument {
  return { ...doc, [section]: next };
}

/** Moves an element of a list by delta places (no change at the ends). */
export function move<T>(list: readonly T[], index: number, delta: number): T[] {
  const target = index + delta;
  if (index < 0 || index >= list.length || target < 0 || target >= list.length) return [...list];
  const next = [...list];
  const [item] = next.splice(index, 1);
  if (item !== undefined) next.splice(target, 0, item);
  return next;
}

export function customKey(id: string): SectionKey {
  return `custom:${id}`;
}

/** The order the sections render in: the layout's, then the rest (as the backend does). */
export function sectionOrder(doc: CvDocument): SectionKey[] {
  const existing = new Set<string>([...standardSections, ...doc.custom_sections.map((s) => customKey(s.id))]);
  const order: SectionKey[] = [];
  for (const key of doc.layout.section_order) {
    if (existing.has(key) && !order.includes(key)) order.push(key);
  }
  for (const key of [...standardSections, ...doc.custom_sections.map((s) => customKey(s.id))]) {
    if (!order.includes(key)) order.push(key);
  }
  return order;
}

export function moveSection(doc: CvDocument, key: SectionKey, delta: number): CvDocument {
  const order = sectionOrder(doc);
  return { ...doc, layout: { ...doc.layout, section_order: move(order, order.indexOf(key), delta) } };
}

export function isHidden(doc: CvDocument, key: SectionKey): boolean {
  return doc.layout.hidden_sections.includes(key);
}

export function toggleHidden(doc: CvDocument, key: SectionKey): CvDocument {
  const hidden = isHidden(doc, key)
    ? doc.layout.hidden_sections.filter((k) => k !== key)
    : [...doc.layout.hidden_sections, key];
  return { ...doc, layout: { ...doc.layout, hidden_sections: hidden } };
}

/** Removes a custom section with its place in the order and the hidden list. */
export function removeCustomSection(doc: CvDocument, id: string): CvDocument {
  const key = customKey(id);
  return {
    ...doc,
    custom_sections: doc.custom_sections.filter((s) => s.id !== id),
    layout: {
      ...doc.layout,
      section_order: doc.layout.section_order.filter((k) => k !== key),
      hidden_sections: doc.layout.hidden_sections.filter((k) => k !== key),
    },
  };
}

/** A document with every section empty, keeping the layout: "start empty" instead of the sample. */
export function emptyDocument(from: CvDocument): CvDocument {
  return {
    schema_version: 1,
    basics: { name: '', headline: '', email: '', phone: '', location: {}, profiles: [], summary: '' },
    work: [],
    education: [],
    skills: [],
    projects: [],
    certifications: [],
    languages: [],
    awards: [],
    publications: [],
    volunteer: [],
    interests: [],
    custom_sections: [],
    layout: { ...from.layout, photo_visible: false, section_order: [], hidden_sections: [] },
  };
}

// ---- What the backend would refuse, checked before saving ----

export type FieldProblem = 'required' | 'date' | 'url' | 'email' | 'endBeforeStart' | 'country';

/** Problems by field path ("basics.name", "work.0.company"). */
export type Problems = Record<string, FieldProblem>;

const monthPattern = /^[0-9]{4}-(0[1-9]|1[0-2])(-(0[1-9]|[12][0-9]|3[01]))?$/;

export function isCvDate(value: string): boolean {
  if (!monthPattern.test(value)) return false;
  if (value.length === 7) return true;
  const date = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().startsWith(value);
}

export function isUrl(value: string): boolean {
  if (/\s/.test(value)) return false;
  try {
    const url = new URL(value);
    return (url.protocol === 'http:' || url.protocol === 'https:') && url.host !== '';
  } catch {
    return false;
  }
}

const requiredFields: Record<ListSection, readonly string[]> = {
  work: ['position', 'company', 'start_date'],
  education: ['institution'],
  skills: ['name'],
  projects: ['name'],
  certifications: ['name'],
  languages: ['language'],
  awards: ['title'],
  publications: ['name'],
  volunteer: ['organization'],
  interests: ['name'],
};

const dateFields = ['start_date', 'end_date', 'date', 'release_date'] as const;
const urlFields = ['url'] as const;

function text(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

/** What must be fixed before the document can be saved. */
export function problems(doc: CvDocument): Problems {
  const out: Problems = {};
  if (!text(doc.basics.name)) out['basics.name'] = 'required';
  const email = text(doc.basics.email);
  if (email && !/^[^@\s]+@[^@\s]+$/.test(email)) out['basics.email'] = 'email';
  const website = text(doc.basics.website);
  if (website && !isUrl(website)) out['basics.website'] = 'url';
  const country = text(doc.basics.location.country_code);
  if (country && !/^[A-Za-z]{2}$/.test(country)) out['basics.location.country_code'] = 'country';
  doc.basics.profiles.forEach((p, i) => {
    if (!text(p.network)) out[`basics.profiles.${String(i)}.network`] = 'required';
    if (!isUrl(text(p.url))) out[`basics.profiles.${String(i)}.url`] = text(p.url) ? 'url' : 'required';
  });
  for (const section of listSections) {
    items(doc, section).forEach((item, i) => {
      const path = `${section}.${String(i)}`;
      for (const field of requiredFields[section]) {
        if (!text(item[field])) out[`${path}.${field}`] = 'required';
      }
      for (const field of dateFields) {
        const value = text(item[field]);
        if (value && !isCvDate(value)) out[`${path}.${field}`] = 'date';
      }
      for (const field of urlFields) {
        const value = text(item[field]);
        if (value && !isUrl(value)) out[`${path}.${field}`] = 'url';
      }
      const start = text(item['start_date']);
      const end = text(item['end_date']);
      if (isCvDate(start) && isCvDate(end) && end.slice(0, 7) < start.slice(0, 7))
        out[`${path}.end_date`] = 'endBeforeStart';
    });
  }
  doc.custom_sections.forEach((s, i) => {
    if (!text(s.title)) out[`custom_sections.${String(i)}.title`] = 'required';
    s.items.forEach((item, j) => {
      if (!text(item.title)) out[`custom_sections.${String(i)}.items.${String(j)}.title`] = 'required';
    });
  });
  return out;
}

// ---- The document as it is sent ----

/** Trims texts, drops empty optional values and blank list entries: what PUT /api/v1/cv gets. */
export function toWire(doc: CvDocument): CvDocument {
  return clean(doc, '') as CvDocument;
}

// The texts of basics are required even when empty; every other empty text is an absent value.
const requiredBasics = new Set(['name', 'headline', 'email', 'phone', 'summary']);

function clean(value: unknown, parent: string): unknown {
  if (typeof value === 'string') return value.trim();
  if (Array.isArray(value)) {
    return value.map((v) => clean(v, '')).filter((v) => v !== '');
  }
  if (typeof value === 'object' && value !== null) {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value)) {
      if (v === undefined || v === null) continue;
      const c = clean(v, k);
      if (c === '' && !(parent === 'basics' && requiredBasics.has(k))) continue;
      out[k] = c;
    }
    return out;
  }
  return value;
}
