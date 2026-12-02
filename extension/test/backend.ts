// A fake CVEnhanced backend for the worker's unit tests: fetch() answered by method and path, the
// requests recorded, and sample answers in the contract's shapes (fictional data, D-24).
import { vi } from 'vitest';
import type { components } from '../src/shared/api/schema.gen';

type Schemas = components['schemas'];

export const BACKEND = 'http://localhost:8494';
export const TOKEN = `cve_${'Tk3nOnlyForTests_'.repeat(3).slice(0, 43)}`;
export const LISTING_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e42';
export const TAILORING_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50';

export interface Recorded {
  method: string;
  path: string;
  url: URL;
  body: unknown;
  authorization: string | null;
}

type Answer = Response | ((request: Recorded) => Response);

export function json(status: number, body: unknown, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } });
}

/** An error answer in the catalogue's shape. */
export function apiError(status: number, statusName: string): Response {
  return json(status, { status_code: 1000 + status, status_name: statusName, trace_id: 'trace', message: 'A message for developers' });
}

function patternOf(route: string): RegExp {
  const escaped = route.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replace(/\{[^}]+\}/g, '[^/]+');
  return new RegExp(`^${escaped}$`);
}

/**
 * Routes like `GET /api/v1/tailorings/{id}`. A route answers with one Response (cloned per call),
 * a function, or a queue of them (`once`). Unknown routes answer 404 NOT_FOUND.
 */
export function fakeBackend() {
  const routes: { method: string; route: string; pattern: RegExp; answers: Answer[]; sticky: Answer | null }[] = [];
  const calls: Recorded[] = [];

  const find = (method: string, path: string) =>
    routes
      .filter((r) => r.method === method && r.pattern.test(path))
      // A literal path wins over one with parameters (match-preview before {id}).
      .sort((a, b) => (a.route.match(/\{/g)?.length ?? 0) - (b.route.match(/\{/g)?.length ?? 0))[0];

  const fetch = vi.fn(async (request: Request): Promise<Response> => {
    const url = new URL(request.url);
    const text = request.method === 'GET' ? '' : await request.text();
    const recorded: Recorded = {
      method: request.method,
      path: url.pathname,
      url,
      body: text === '' ? undefined : (JSON.parse(text) as unknown),
      authorization: request.headers.get('Authorization'),
    };
    calls.push(recorded);
    const route = find(request.method, url.pathname);
    const answer = route?.answers.shift() ?? route?.sticky ?? null;
    if (answer === null) return apiError(404, 'NOT_FOUND');
    return typeof answer === 'function' ? answer(recorded) : answer.clone();
  });

  const api = {
    fetch,
    calls,
    /** Answers every call of the route the same way. */
    on(method: string, route: string, answer: Answer) {
      const existing = routes.find((r) => r.method === method && r.route === route);
      if (existing) existing.sticky = answer;
      else routes.push({ method, route, pattern: patternOf(route), answers: [], sticky: answer });
      return api;
    },
    /** Answers the next call of the route (before any sticky answer). */
    once(method: string, route: string, answer: Answer) {
      const existing = routes.find((r) => r.method === method && r.route === route);
      if (existing) existing.answers.push(answer);
      else routes.push({ method, route, pattern: patternOf(route), answers: [answer], sticky: null });
      return api;
    },
    calledWith(method: string, route: string): Recorded[] {
      const pattern = patternOf(route);
      return calls.filter((c) => c.method === method && pattern.test(c.path));
    },
  };
  return api;
}

export type FakeBackend = ReturnType<typeof fakeBackend>;

const NOW = '2026-11-28T10:00:00Z';

export function listingSummary(overrides: Partial<Schemas['ListingSummary']> = {}): Schemas['ListingSummary'] {
  return {
    id: LISTING_ID,
    source: 'generic',
    url: 'https://jobs.example/jobs/1',
    title: 'Senior Go Engineer',
    company: 'Example Systems Kft.',
    location: 'Budapest',
    workplace_type: 'hybrid',
    status: 'saved',
    applied_at: null,
    deadline: null,
    created_at: NOW,
    updated_at: NOW,
    ...overrides,
  };
}

export function savedListing(overrides: Partial<Schemas['ListingSummary']> = {}): Schemas['ListingSaved'] {
  const summary = listingSummary(overrides);
  return {
    created: true,
    listing: {
      ...summary,
      canonical_url: null,
      employment_type: '',
      salary_text: '',
      description_text: 'Senior Go Engineer',
      requirements: [],
      nice_to_have: [],
      responsibilities: [],
      benefits: [],
      extra_info: [],
      language: 'en',
      posted_at: null,
      apply_url: null,
      detection: 'json_ld',
      confidence: 0.9,
      captured_at: NOW,
      notes: '',
      status_history: [],
    },
  };
}

function document(): Schemas['CvDocument'] {
  return {
    schema_version: 1,
    basics: {
      name: 'Jordan Sample',
      headline: 'Backend engineer for payment services',
      email: 'jordan@example.com',
      phone: '',
      location: {},
      profiles: [],
      summary: 'Backend engineer with nine years of payment services in Go and PostgreSQL.',
    },
    work: [
      {
        id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001',
        company: 'Example Payments Ltd.',
        position: 'Senior Backend Engineer',
        start_date: '2021-03',
        highlights: ['Led the move to an event-driven design.', 'Mentored four engineers.'],
        keywords: ['Go'],
      },
      {
        id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000002',
        company: 'Sample Logistics Zrt.',
        position: 'Backend Developer',
        start_date: '2017-09',
        end_date: '2021-02',
        highlights: ['Built the route planning service.', 'Cut cloud costs.'],
        keywords: [],
      },
    ],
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
    layout: {
      template_id: 'ats_classic',
      section_order: ['summary', 'work'],
      hidden_sections: [],
      accent: 'teal',
      photo_visible: false,
      page_size: 'A4',
      font_scale: 'normal',
      language: 'en',
    },
  };
}

export function tailoring(overrides: Partial<Schemas['Tailoring']> = {}): Schemas['Tailoring'] {
  return {
    id: TAILORING_ID,
    listing_id: LISTING_ID,
    listing_title: 'Senior Go Engineer',
    listing_company: 'Example Systems Kft.',
    status: 'pending',
    language: 'en',
    template_id: 'ats_classic',
    include_cover_letter: false,
    revision: 0,
    change_log: [],
    created_at: NOW,
    updated_at: NOW,
    ...overrides,
  };
}

export function readyTailoring(overrides: Partial<Schemas['Tailoring']> = {}): Schemas['Tailoring'] {
  const finding = (rule: Schemas['HonestyRule']): Schemas['HonestyFinding'] => ({ rule, section: 'work', values: ['60'] });
  return tailoring({
    status: 'ready',
    revision: 1,
    document: document(),
    source_document: document(),
    match: {
      score: 75,
      matched_keywords: ['Go', 'PostgreSQL', 'Kubernetes'],
      missing_keywords: ['Rust'],
      requirement_coverage: [
        { requirement: 'Go and PostgreSQL in production', covered: true, evidence_item_ids: ['0193b3a4-6f3e-7c2a-9d1e-5b8f0c000001'] },
        { requirement: 'Kubernetes', covered: true, evidence_item_ids: [] },
        { requirement: 'Rust', covered: false, evidence_item_ids: [] },
      ],
      notes: ['Lead with the payments work.'],
    },
    honesty_report: { checked: true, rejected_changes: [finding('new_number'), finding('fixed_field'), finding('skill_not_in_cv')], user_unverified: [] },
    ...overrides,
  });
}

export function tailoringPage(items: Schemas['TailoringSummary'][]): Schemas['TailoringPage'] {
  return { items, next_cursor: null };
}

export function summaryOf(t: Schemas['Tailoring']): Schemas['TailoringSummary'] {
  const summary: Schemas['TailoringSummary'] = {
    id: t.id,
    listing_id: t.listing_id,
    listing_title: t.listing_title,
    listing_company: t.listing_company,
    status: t.status,
    language: t.language,
    template_id: t.template_id,
    reverted_changes: t.honesty_report?.rejected_changes.length ?? 0,
    created_at: t.created_at,
    updated_at: t.updated_at,
  };
  if (t.match !== undefined) summary.score = t.match.score;
  if (t.error_code !== undefined) summary.error_code = t.error_code;
  if (t.cover_letter !== undefined) summary.cover_letter_status = t.cover_letter.status;
  return summary;
}

export function info(aiConfigured: boolean): Schemas['Info'] {
  return {
    name: 'cvenhanced',
    version: 'dev',
    commit: 'unknown',
    env: 'test',
    login_enabled: false,
    owner_mode: true,
    ai_configured: aiConfigured,
    ai_provider: aiConfigured ? 'fake' : null,
  };
}
