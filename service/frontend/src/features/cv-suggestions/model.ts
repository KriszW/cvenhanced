import type { CvDocument, Suggestion } from './queries';

/** A placeholder the owner fills in: square brackets around a short text ("[X%]"), as the API's. */
const placeholderPattern = /\[[^[\]\n]{1,40}\]/g;

/** The placeholders of a proposal, each once, in order. */
export function placeholders(text: string): string[] {
  return [...new Set(text.match(placeholderPattern) ?? [])];
}

/** The proposal's placeholders a text still holds (accepting it would be refused). */
export function remainingPlaceholders(proposed: string | null, text: string): string[] {
  if (!proposed) return [];
  return placeholders(proposed).filter((p) => text.includes(p));
}

/** Names of the CV's entries by id ("Position, Company"), for the suggestions' headings. */
export function itemLabels(doc: CvDocument): Map<string, string> {
  const join = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(', ');
  const labels = new Map<string, string>();
  for (const w of doc.work) labels.set(w.id, join(w.position, w.company));
  for (const e of doc.education) labels.set(e.id, join(e.study_type, e.area, e.institution));
  for (const p of doc.projects) labels.set(p.id, p.name);
  for (const v of doc.volunteer) labels.set(v.id, join(v.position, v.organization));
  for (const a of doc.awards) labels.set(a.id, a.title);
  for (const p of doc.publications) labels.set(p.id, p.name);
  for (const s of doc.custom_sections) for (const it of s.items) labels.set(it.id, join(s.title, it.title));
  return labels;
}

export type SectionKey = 'basics' | 'work' | 'education' | 'projects' | 'volunteer' | 'awards' | 'publications' | 'custom' | 'whole';

const sectionOrder: readonly SectionKey[] = ['whole', 'basics', 'work', 'education', 'projects', 'volunteer', 'awards', 'publications', 'custom'];

/** The section a suggestion's `section` names (custom sections together; empty: the whole CV). */
export function sectionOf(section: string): SectionKey {
  if (section === '') return 'whole';
  if (section.startsWith('custom:')) return 'custom';
  return (sectionOrder as readonly string[]).includes(section) ? (section as SectionKey) : 'custom';
}

/** Suggestions by section, in the CV's usual order, each section's in their own order. */
export function bySection(items: readonly Suggestion[]): [SectionKey, Suggestion[]][] {
  const groups = new Map<SectionKey, Suggestion[]>();
  for (const s of items) {
    const key = sectionOf(s.section);
    groups.set(key, [...(groups.get(key) ?? []), s]);
  }
  return sectionOrder.filter((k) => groups.has(k)).map((k) => [k, groups.get(k) ?? []]);
}

type PlainField = 'headline' | 'summary' | 'position' | 'description' | 'area' | 'email' | 'phone' | 'location' | 'dates' | 'highlights';

export type FieldLabel = { key: 'highlight'; number: number } | { key: PlainField } | null;

const plainFields: Readonly<Record<string, PlainField>> = {
  '/headline': 'headline',
  '/summary': 'summary',
  '/position': 'position',
  '/description': 'description',
  '/area': 'area',
  '/email': 'email',
  '/phone': 'phone',
  '/location': 'location',
  '/highlights': 'highlights',
  '/start_date': 'dates',
  '/end_date': 'dates',
};

/** What a suggestion's field is called ("/highlights/2" is bullet point 3). */
export function fieldLabel(field: string): FieldLabel {
  const bullet = /^\/highlights\/(\d+)$/.exec(field);
  if (bullet) return { key: 'highlight', number: Number(bullet[1]) + 1 };
  const plain = plainFields[field];
  return plain ? { key: plain } : null;
}