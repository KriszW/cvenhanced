import type { Schemas } from '@/shared/api/client';

/** A small fictional CV document (D-24) for the cv feature's tests. */
export function sampleDocument(): Schemas['CvDocument'] {
  return {
    schema_version: 1,
    basics: {
      name: 'Jordan Sample',
      headline: 'Senior Backend Engineer',
      email: 'jordan.sample@example.com',
      phone: '+36 1 555 0123',
      location: { city: 'Budapest', country_code: 'HU' },
      website: 'https://jordan.example.com',
      profiles: [],
      summary: 'Builds calm services.',
    },
    work: [
      {
        id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001',
        company: 'Example Payments Ltd.',
        position: 'Senior Backend Engineer',
        start_date: '2021-03',
        highlights: ['Cut latency by 40%.'],
        keywords: ['Go'],
      },
    ],
    education: [],
    skills: [{ id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000005', name: 'Backend', keywords: ['Go'] }],
    projects: [],
    certifications: [],
    languages: [{ id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c00000a', language: 'Hungarian', fluency: 'native' }],
    awards: [],
    publications: [],
    volunteer: [],
    interests: [],
    custom_sections: [],
    layout: {
      template_id: 'ats_classic',
      section_order: ['summary', 'work', 'skills'],
      hidden_sections: [],
      accent: 'teal',
      photo_visible: false,
      page_size: 'A4',
      font_scale: 'normal',
      language: 'en',
    },
  };
}

export function mainCv(overrides: Partial<Schemas['MainCv']> = {}): Schemas['MainCv'] {
  return { document: sampleDocument(), revision: 0, updated_at: null, is_sample: true, ...overrides };
}
