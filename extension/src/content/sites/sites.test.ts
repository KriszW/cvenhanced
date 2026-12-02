import { describe, expect, it } from 'vitest';
import { fixtureDoc, NOW, summary } from '../../../test/helpers';
import type { ListingCapture } from '../../shared/listing';
import { detectListing, looksLikeJobPage } from '../detect';
import { siteFor } from './index';

interface Case {
  fixture: string;
  url: string;
  expected: Partial<ListingCapture>;
  /** Items each section must contain (a substring of one item). */
  sections: Partial<Record<'requirements' | 'nice_to_have' | 'responsibilities' | 'benefits', string[]>>;
  extra?: { label: RegExp; value: RegExp }[];
}

const CASES: Case[] = [
  {
    fixture: 'sites/linkedin.html',
    url: 'https://www.linkedin.com/jobs/view/4000000001/',
    expected: {
      source: 'linkedin',
      detection: 'site',
      title: 'Senior Platform Engineer',
      company: 'Brightfold Systems',
      location: 'Budapest, Hungary',
      workplace_type: 'hybrid',
      employment_type: 'Full-time',
      language: 'en',
    },
    sections: {
      responsibilities: ['Design and run the shared platform', 'Own the build pipeline', 'Lead incident reviews'],
      requirements: ['5+ years', 'Linux and networking', 'infrastructure as code'],
      nice_to_have: ['Kubernetes operators'],
      benefits: ['Flexible hours', 'training budget'],
    },
  },
  {
    fixture: 'sites/indeed.html',
    url: 'https://www.indeed.com/viewjob?jk=0123456789abcdef',
    expected: {
      source: 'indeed',
      detection: 'site',
      title: 'Data Analyst',
      company: 'Kestrel Finch Analytics',
      location: 'Remote in Vienna',
      workplace_type: 'remote',
      salary_text: '€52,000 - €60,000 a year',
      employment_type: 'Full-time',
      apply_url: 'https://apply.example.org/kestrel-finch/123',
    },
    sections: {
      responsibilities: ['weekly sales and stock reports', 'ad-hoc questions'],
      requirements: ['Fluent SQL', 'BI tool', 'written English'],
      benefits: ['Fully remote within the EU', '30 days'],
    },
  },
  {
    fixture: 'sites/glassdoor.html',
    url: 'https://www.glassdoor.de/job-listing/backend-entwickler-go-halcyon-grid-JV_IC2622109_KO0,21_KE22,34.htm?jl=1009000000001',
    expected: {
      source: 'glassdoor',
      detection: 'site',
      title: 'Backend Entwickler (Go) (m/w/d)',
      company: 'Halcyon Grid GmbH',
      location: 'Berlin',
      salary_text: '65.000 € – 80.000 € (Schätzung des Arbeitgebers)',
      language: 'de',
    },
    sections: {
      responsibilities: ['Dienste in Go', 'Schnittstellen'],
      requirements: ['drei Jahre Erfahrung mit Go', 'PostgreSQL', 'Deutschkenntnisse'],
      nice_to_have: ['OCPP'],
      benefits: ['30 Tage Urlaub', 'Jobticket'],
    },
  },
  {
    fixture: 'sites/greenhouse.html',
    url: 'https://job-boards.greenhouse.io/lumenorchard/jobs/7000000001',
    expected: {
      source: 'greenhouse',
      detection: 'site',
      title: 'Product Designer',
      company: 'Lumen Orchard',
      location: 'Lisbon, Portugal (Hybrid)',
      workplace_type: 'hybrid',
      employment_type: 'full_time',
      posted_at: '2026-11-18T00:00:00.000Z',
      apply_url: 'https://job-boards.greenhouse.io/lumenorchard/jobs/7000000001#app',
    },
    sections: {
      responsibilities: ['planting calendar', 'usability sessions'],
      requirements: ['portfolio', 'prototyping tools'],
      nice_to_have: ['grow your own vegetables'],
      benefits: ['Four-day week'],
    },
  },
  {
    fixture: 'sites/lever.html',
    url: 'https://jobs.lever.co/ironbark/1b7c3f2a-0000-4000-8000-000000000001',
    expected: {
      source: 'lever',
      detection: 'site',
      title: 'Site Reliability Engineer',
      company: 'Ironbark Freight',
      location: 'Remote — Europe',
      employment_type: 'Full-time',
      workplace_type: 'remote',
      apply_url: 'https://jobs.lever.co/ironbark/1b7c3f2a-0000-4000-8000-000000000001/apply',
    },
    sections: {
      responsibilities: ['on-call rotation', 'service level objectives'],
      requirements: ['public cloud', 'debugging habits'],
      nice_to_have: ['logistics'],
      benefits: ['Home office budget', 'Rail pass'],
    },
    extra: [{ label: /^Team$/, value: /Infrastructure – Platform/ }],
  },
  {
    fixture: 'sites/workday.html',
    url: 'https://meridian.wd3.myworkdayjobs.com/en-US/meridian/job/Debrecen/Financial-Controller_R-0042',
    expected: {
      source: 'workday',
      detection: 'site',
      title: 'Financial Controller',
      company: 'Meridian Tidewater Zrt.',
      location: 'Debrecen, Hungary',
      employment_type: 'Full time',
      workplace_type: 'hybrid',
      apply_url: 'https://meridian.wd3.myworkdayjobs.com/en-US/meridian/job/Debrecen/Financial-Controller_R-0042/apply',
    },
    sections: {
      responsibilities: ['monthly close', 'yearly budget'],
      requirements: ['Degree in finance', 'Five years in controlling'],
      nice_to_have: ['transport or logistics'],
    },
    extra: [
      { label: /job requisition id/i, value: /R-0042/ },
      { label: /posted on/i, value: /3 Days Ago/ },
    ],
  },
  {
    fixture: 'sites/smartrecruiters.html',
    url: 'https://jobs.smartrecruiters.com/VerdantLoop/744000000000001-customer-success-manager',
    expected: {
      source: 'smartrecruiters',
      detection: 'site',
      title: 'Customer Success Manager',
      company: 'Verdant Loop B.V.',
      location: 'Amsterdam, Netherlands',
      employment_type: 'Full-time',
      workplace_type: 'hybrid',
    },
    sections: {
      responsibilities: ['Onboard new restaurant partners', 'quarterly reviews'],
      requirements: ['customer success role', 'Dutch and English'],
      benefits: ['bike allowance'],
    },
  },
  {
    fixture: 'sites/ashby.html',
    url: 'https://jobs.ashbyhq.com/quillmark/0f9e8d7c-0000-4000-8000-000000000003',
    expected: {
      source: 'ashby',
      detection: 'site',
      title: 'Machine Learning Engineer',
      company: 'Quillmark Labs',
      location: 'Remote (EU)',
      employment_type: 'Full time',
      workplace_type: 'remote',
      salary_text: '€90K – €120K',
      apply_url: 'https://jobs.ashbyhq.com/quillmark/0f9e8d7c-0000-4000-8000-000000000003/application',
    },
    sections: {
      responsibilities: ['handwriting recognition models', 'Ship models'],
      requirements: ['deep learning frameworks', 'Solid Python'],
      nice_to_have: ['historical documents'],
      benefits: ['Equipment of your choice'],
    },
    extra: [{ label: /^Department$/, value: /^Research$/ }],
  },
  {
    fixture: 'sites/teamtailor.html',
    url: 'https://solsticeferry.teamtailor.com/jobs/1234567-frontend-developer',
    expected: {
      source: 'teamtailor',
      detection: 'site',
      title: 'Frontend Developer',
      company: 'Solstice Ferry',
      location: 'Stockholm',
      employment_type: 'Full-time',
      workplace_type: 'hybrid',
      apply_url: 'https://solsticeferry.teamtailor.com/jobs/1234567-frontend-developer/applications/new',
    },
    sections: {
      responsibilities: ['booking flow', 'accessibility'],
      requirements: ['modern TypeScript', 'test what you build'],
      nice_to_have: ['booking product'],
      benefits: ['Free ferry trips'],
    },
    extra: [{ label: /^Department$/, value: /^Engineering$/ }],
  },
  {
    fixture: 'sites/personio.html',
    url: 'https://halbmond.jobs.personio.de/job/1500001',
    expected: {
      source: 'personio',
      detection: 'site',
      title: 'Werkstudent Marketing (m/w/d)',
      company: 'Halbmond Werkstätten GmbH',
      location: 'Hamburg',
      employment_type: 'Teilzeit',
      workplace_type: 'hybrid',
      apply_url: 'https://halbmond.jobs.personio.de/job/1500001#apply',
      language: 'de',
    },
    sections: {
      responsibilities: ['sozialen Medien', 'Kampagnen'],
      requirements: ['Marketing oder Kommunikation', 'schreiben gern'],
      nice_to_have: ['Newslettern'],
      benefits: ['Flexible Arbeitszeiten'],
    },
  },
  {
    fixture: 'sites/stepstone.html',
    url: 'https://www.stepstone.de/stellenangebote--Java-Entwickler-m-w-d-Muenchen-Seeufer-Logistik-AG--1234567-inline.html',
    expected: {
      source: 'stepstone',
      detection: 'site',
      title: 'Java Entwickler (m/w/d)',
      company: 'Seeufer Logistik AG',
      location: 'München',
      employment_type: 'Vollzeit, Feste Anstellung',
      workplace_type: 'hybrid',
      salary_text: '60.000 € – 75.000 €',
      posted_at: '2026-11-20T08:00:00.000Z',
    },
    sections: {
      responsibilities: ['Tourenplanungssystem', 'Disposition'],
      requirements: ['Java und Spring', 'Teamfähigkeit'],
      nice_to_have: ['Routenoptimierung'],
      benefits: ['Altersvorsorge', 'Kantine'],
    },
    extra: [{ label: /^Kontakt$/, value: /Alex Example/ }],
  },
  {
    fixture: 'sites/profession-hu.html',
    url: 'https://www.profession.hu/allas/junior-szoftverfejleszto-toparti-szoftver-kft-szeged-1234567',
    expected: {
      source: 'profession_hu',
      detection: 'site',
      title: 'Junior szoftverfejlesztő',
      company: 'Tóparti Szoftver Kft.',
      location: 'Szeged',
      employment_type: 'Teljes munkaidő',
      workplace_type: 'hybrid',
      language: 'hu',
    },
    sections: {
      responsibilities: ['Új funkciók', 'Hibák javítása'],
      requirements: ['JavaScript', 'kommunikációs', 'angol'],
      nice_to_have: ['hobbiprojekt'],
      benefits: ['Mentorprogram', 'Cafeteria'],
    },
    extra: [{ label: /Jelentkezési határidő/, value: /2026\. december 31\./ }],
  },
];

describe('site extractors', () => {
  it('cover every site of D-13', () => {
    expect(new Set(CASES.map((c) => c.expected.source)).size).toBe(12);
  });

  for (const c of CASES) {
    describe(c.expected.source ?? c.fixture, () => {
      const doc = fixtureDoc(c.fixture);
      const capture = detectListing(doc, c.url, { mode: 'auto', now: NOW });

      it('is found by its hostname and job URL', () => {
        const site = siteFor(new URL(c.url));
        expect(site?.source).toBe(c.expected.source);
        expect(site?.isJobUrl(new URL(c.url))).toBe(true);
        expect(looksLikeJobPage(doc, c.url)).toBe(true);
      });

      it('extracts the listing fields', () => {
        expect(summary(capture)).toMatchObject({ ...c.expected, url: c.url, captured_at: NOW.toISOString() });
        expect(capture?.confidence).toBeGreaterThanOrEqual(0.9);
        expect(capture?.description_text.length).toBeGreaterThan(50);
      });

      it('splits the description into sections', () => {
        for (const [key, needles] of Object.entries(c.sections)) {
          const items = capture?.[key as keyof Case['sections']] ?? [];
          for (const needle of needles) {
            expect(items.some((item) => item.includes(needle)), `${key} has "${needle}" in ${JSON.stringify(items)}`).toBe(true);
          }
        }
        // No item lands in two sections.
        const all = [capture?.requirements, capture?.nice_to_have, capture?.responsibilities, capture?.benefits].flatMap((l) => l ?? []);
        expect(new Set(all).size).toBe(all.length);
      });

      if (c.extra) {
        it('keeps labelled facts as extra_info', () => {
          for (const { label, value } of c.extra ?? []) {
            expect(
              capture?.extra_info.some((e) => label.test(e.label) && value.test(e.value)),
              `${String(label)} in ${JSON.stringify(capture?.extra_info)}`,
            ).toBe(true);
          }
        });
      }
    });
  }

  it('does not run a site extractor on the site\'s other pages', () => {
    const doc = fixtureDoc('sites/linkedin.html');
    expect(siteFor(new URL('https://www.linkedin.com/feed/'))?.isJobUrl(new URL('https://www.linkedin.com/feed/'))).toBe(false);
    // Same markup on a non-job URL of the site: no site detection.
    const capture = detectListing(doc, 'https://www.linkedin.com/feed/', { mode: 'auto', now: NOW });
    expect(capture?.detection).not.toBe('site');
  });

  it('follows the LinkedIn search view, where the listing is chosen by currentJobId', () => {
    const url = 'https://www.linkedin.com/jobs/search/?currentJobId=4000000001&keywords=platform';
    expect(siteFor(new URL(url))?.isJobUrl(new URL(url))).toBe(true);
    expect(detectListing(fixtureDoc('sites/linkedin.html'), url, { mode: 'auto', now: NOW })?.title).toBe('Senior Platform Engineer');
  });

  it('reads the LinkedIn guest view and its criteria list', () => {
    const doc = new DOMParser().parseFromString(
      `<h1 class="top-card-layout__title">Support Specialist</h1>
       <a class="topcard__org-name-link">Brightfold Systems</a><span class="topcard__flavor--bullet">Vienna, Austria</span>
       <div class="show-more-less-html__markup"><p>We help riders.</p><p><strong>Responsibilities</strong></p><ul><li>Answer tickets.</li></ul></div>
       <ul><li class="description__job-criteria-item"><h3 class="description__job-criteria-subheader">Employment type</h3><span class="description__job-criteria-text">Part-time</span></li></ul>`,
      'text/html',
    );
    const capture = detectListing(doc, 'https://www.linkedin.com/jobs/view/4000000002/', { mode: 'auto', now: NOW });
    expect(capture).toMatchObject({ title: 'Support Specialist', company: 'Brightfold Systems', location: 'Vienna, Austria', employment_type: 'Part-time' });
    expect(capture?.responsibilities).toEqual(['Answer tickets.']);
  });
});
