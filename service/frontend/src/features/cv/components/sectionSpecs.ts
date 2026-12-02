import type { ListSection, CvItem } from '../model';
import type { FieldSpec } from './ItemsEditor';

function s(item: CvItem, key: string): string {
  const value = item[key];
  return typeof value === 'string' ? value.trim() : '';
}

function join(...parts: string[]): string {
  return parts.filter(Boolean).join(', ');
}

export interface SectionSpec {
  fields: readonly FieldSpec[];
  titleOf: (item: CvItem) => string;
  max: number;
}

/** How each list section's items are edited, in the order the fields show. */
export const sectionSpecs: Record<ListSection, SectionSpec> = {
  work: {
    max: 50,
    titleOf: (i) => join(s(i, 'position'), s(i, 'company')),
    fields: [
      { key: 'position', kind: 'text', label: 'position', required: true },
      { key: 'company', kind: 'text', label: 'company', required: true },
      { key: 'location', kind: 'text', label: 'location' },
      { key: 'employment_type', kind: 'employmentType', label: 'employmentType' },
      { key: 'start_date', kind: 'month', label: 'startDate', required: true },
      { key: 'end_date', kind: 'month', label: 'endDate', description: 'endDateDescription' },
      { key: 'summary', kind: 'textarea', label: 'description' },
      { key: 'highlights', kind: 'bullets', label: 'highlights' },
      { key: 'keywords', kind: 'tags', label: 'keywords' },
      { key: 'url', kind: 'url', label: 'url', wide: true },
    ],
  },
  education: {
    max: 30,
    titleOf: (i) => join(s(i, 'study_type'), s(i, 'area'), s(i, 'institution')),
    fields: [
      { key: 'institution', kind: 'text', label: 'institution', required: true },
      { key: 'study_type', kind: 'text', label: 'studyType' },
      { key: 'area', kind: 'text', label: 'area' },
      { key: 'score', kind: 'text', label: 'score' },
      { key: 'start_date', kind: 'month', label: 'startDate' },
      { key: 'end_date', kind: 'month', label: 'endDate' },
      { key: 'highlights', kind: 'bullets', label: 'highlights' },
      { key: 'courses', kind: 'tags', label: 'courses' },
    ],
  },
  skills: {
    max: 100,
    titleOf: (i) => s(i, 'name'),
    fields: [
      { key: 'name', kind: 'text', label: 'skillName', required: true },
      { key: 'level', kind: 'text', label: 'level' },
      { key: 'category', kind: 'text', label: 'category' },
      { key: 'keywords', kind: 'tags', label: 'keywords' },
    ],
  },
  projects: {
    max: 50,
    titleOf: (i) => s(i, 'name'),
    fields: [
      { key: 'name', kind: 'text', label: 'projectName', required: true },
      { key: 'url', kind: 'url', label: 'url' },
      { key: 'start_date', kind: 'month', label: 'startDate' },
      { key: 'end_date', kind: 'month', label: 'endDate' },
      { key: 'description', kind: 'textarea', label: 'description' },
      { key: 'highlights', kind: 'bullets', label: 'highlights' },
      { key: 'keywords', kind: 'tags', label: 'keywords' },
    ],
  },
  certifications: {
    max: 50,
    titleOf: (i) => s(i, 'name'),
    fields: [
      { key: 'name', kind: 'text', label: 'certificationName', required: true },
      { key: 'issuer', kind: 'text', label: 'issuer' },
      { key: 'date', kind: 'month', label: 'date' },
      { key: 'url', kind: 'url', label: 'url' },
    ],
  },
  languages: {
    max: 30,
    titleOf: (i) => s(i, 'language'),
    fields: [
      { key: 'language', kind: 'text', label: 'language', required: true },
      { key: 'fluency', kind: 'fluency', label: 'fluency', required: true },
    ],
  },
  awards: {
    max: 50,
    titleOf: (i) => s(i, 'title'),
    fields: [
      { key: 'title', kind: 'text', label: 'awardTitle', required: true },
      { key: 'awarder', kind: 'text', label: 'awarder' },
      { key: 'date', kind: 'month', label: 'date' },
      { key: 'summary', kind: 'textarea', label: 'description' },
    ],
  },
  publications: {
    max: 50,
    titleOf: (i) => s(i, 'name'),
    fields: [
      { key: 'name', kind: 'text', label: 'publicationName', required: true },
      { key: 'publisher', kind: 'text', label: 'publisher' },
      { key: 'release_date', kind: 'month', label: 'releaseDate' },
      { key: 'url', kind: 'url', label: 'url' },
      { key: 'summary', kind: 'textarea', label: 'description' },
    ],
  },
  volunteer: {
    max: 30,
    titleOf: (i) => join(s(i, 'position'), s(i, 'organization')),
    fields: [
      { key: 'organization', kind: 'text', label: 'organization', required: true },
      { key: 'position', kind: 'text', label: 'role' },
      { key: 'start_date', kind: 'month', label: 'startDate' },
      { key: 'end_date', kind: 'month', label: 'endDate', description: 'endDateDescription' },
      { key: 'summary', kind: 'textarea', label: 'description' },
      { key: 'highlights', kind: 'bullets', label: 'highlights' },
    ],
  },
  interests: {
    max: 30,
    titleOf: (i) => s(i, 'name'),
    fields: [
      { key: 'name', kind: 'text', label: 'interestName', required: true },
      { key: 'keywords', kind: 'tags', label: 'keywords' },
    ],
  },
};

/** The fields of a custom section's entries. */
export const customItemFields: readonly FieldSpec[] = [
  { key: 'title', kind: 'text', label: 'itemTitle', required: true },
  { key: 'subtitle', kind: 'text', label: 'subtitle' },
  { key: 'date', kind: 'text', label: 'freeDate' },
  { key: 'description', kind: 'textarea', label: 'description' },
  { key: 'highlights', kind: 'bullets', label: 'highlights' },
];
