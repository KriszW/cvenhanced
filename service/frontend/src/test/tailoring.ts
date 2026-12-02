import type { Schemas } from '@/shared/api/client';
import { sampleDocument } from './cv';

// Fictional tailorings (D-24) for the tailoring feature's tests.

export const workId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001';
export const skillId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000005';
export const languageId = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c00000a';

export function tailoringId(n: number): string {
  return `0193b3a4-6f3e-7c2a-9d1e-7a0000${String(n).padStart(6, '0')}`;
}

/** The main CV a tailoring starts from: the sample with a second job. */
export function sourceDocument(): Schemas['CvDocument'] {
  const doc = sampleDocument();
  return {
    ...doc,
    work: [
      ...doc.work,
      {
        id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000002',
        company: 'Example Shop Kft.',
        position: 'Backend Engineer',
        start_date: '2018-01',
        end_date: '2021-02',
        highlights: ['Ran the order service.'],
        keywords: [],
      },
    ],
  };
}

/** The tailored CV: the first job rephrased, the second one left out. */
export function tailoredDocument(): Schemas['CvDocument'] {
  const doc = sourceDocument();
  const first = doc.work[0];
  return {
    ...doc,
    basics: { ...doc.basics, summary: 'Builds calm Go services.' },
    work: first ? [{ ...first, highlights: ['Cut API latency by 40%.'] }] : [],
  };
}

export function tailoring(n: number, overrides: Partial<Schemas['Tailoring']> = {}): Schemas['Tailoring'] {
  return {
    id: tailoringId(n),
    listing_id: '0193b3a4-6f3e-7c2a-9d1e-000000000001',
    listing_title: 'Senior Go Developer',
    listing_company: 'Acme Example Kft.',
    status: 'ready',
    language: 'en',
    template_id: 'ats_classic',
    include_cover_letter: false,
    source_cv_revision: 3,
    source_document: sourceDocument(),
    document: tailoredDocument(),
    revision: 1,
    match: {
      score: 67,
      matched_keywords: ['Go', 'PostgreSQL'],
      missing_keywords: ['Kubernetes'],
      requirement_coverage: [
        { requirement: '5+ years of Go', covered: true, evidence_item_ids: [workId] },
        { requirement: 'Kubernetes in production', covered: false, evidence_item_ids: [] },
      ],
      notes: ['Lead with the payments work.'],
    },
    change_log: [{ kind: 'rephrased', section: 'work', item_id: workId, field: 'highlights' }],
    honesty_report: {
      checked: true,
      rejected_changes: [
        {
          rule: 'new_number',
          section: 'work',
          item_id: workId,
          field: 'highlights',
          before: 'Cut latency by 40%.',
          after: 'Cut latency by 70%.',
          values: ['70'],
        },
        { rule: 'skill_not_in_cv', section: 'skills', item_id: skillId, field: 'keywords', values: ['Kubernetes'] },
      ],
      user_unverified: [],
    },
    created_at: '2026-11-28T09:15:00Z',
    updated_at: '2026-11-28T09:16:00Z',
    ...overrides,
  };
}

export function tailoringSummary(n: number, overrides: Partial<Schemas['TailoringSummary']> = {}): Schemas['TailoringSummary'] {
  return {
    id: tailoringId(n),
    listing_id: '0193b3a4-6f3e-7c2a-9d1e-000000000001',
    listing_title: `Listing ${String(n)}`,
    listing_company: `Example ${String(n)} Kft.`,
    status: 'ready',
    language: 'en',
    template_id: 'ats_classic',
    score: 67,
    reverted_changes: 2,
    created_at: '2026-11-28T09:15:00Z',
    updated_at: '2026-11-28T09:16:00Z',
    ...overrides,
  };
}

export function coverLetter(overrides: Partial<Schemas['CoverLetter']> = {}): Schemas['CoverLetter'] {
  return {
    status: 'ready',
    tone: 'formal',
    length: 'medium',
    language: 'en',
    revision: 1,
    content: {
      greeting: 'Dear Hiring Team,',
      paragraphs: ['I build calm Go services.', 'I cut latency by 40%.'],
      closing: 'Kind regards,',
      signature: 'Jordan Sample',
    },
    honesty_report: { checked: true, rejected_changes: [], user_unverified: [] },
    created_at: '2026-11-28T09:20:00Z',
    updated_at: '2026-11-28T09:20:00Z',
    ...overrides,
  };
}
