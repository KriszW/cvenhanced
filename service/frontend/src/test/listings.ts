import { fireEvent } from '@testing-library/react';
import type { Schemas } from '@/shared/api/client';

// Fictional listings for the jobs feature's tests.

export function listingId(n: number): string {
  return `0193b3a4-6f3e-7c2a-9d1e-${String(n).padStart(12, '0')}`;
}

export function summary(n: number, overrides: Partial<Schemas['ListingSummary']> = {}): Schemas['ListingSummary'] {
  return {
    id: listingId(n),
    source: 'generic',
    url: `https://jobs.example.com/${String(n)}`,
    title: `Listing ${String(n)}`,
    company: `Example ${String(n)} Kft.`,
    location: 'Budapest',
    workplace_type: 'hybrid',
    status: 'saved',
    applied_at: null,
    deadline: null,
    created_at: '2026-11-28T09:15:00Z',
    updated_at: '2026-11-28T09:15:00Z',
    ...overrides,
  };
}

export function listing(n: number, overrides: Partial<Schemas['Listing']> = {}): Schemas['Listing'] {
  return {
    id: listingId(n),
    source: 'generic',
    url: 'https://jobs.example.com/listings/4821',
    canonical_url: null,
    title: 'Senior Go Developer',
    company: 'Acme Example Kft.',
    location: 'Budapest',
    employment_type: 'full_time',
    workplace_type: 'hybrid',
    salary_text: '',
    description_text: 'Senior Go Developer\nRequirements:\n5+ years of Go',
    requirements: ['5+ years of Go'],
    nice_to_have: [],
    responsibilities: ['Build services'],
    benefits: ['Flexible hours'],
    extra_info: [{ label: 'Team', value: 'Platform' }],
    language: 'en',
    posted_at: null,
    apply_url: null,
    detection: 'json_ld',
    confidence: 0.9,
    captured_at: '2026-11-28T09:15:00Z',
    status: 'saved',
    applied_at: null,
    notes: '',
    deadline: null,
    status_history: [{ from_status: null, to_status: 'saved', at: '2026-11-28T09:15:00Z', recorded_at: '2026-11-28T09:15:00Z' }],
    created_at: '2026-11-28T09:15:00Z',
    updated_at: '2026-11-28T09:15:00Z',
    ...overrides,
  };
}

export function dropped(overrides: Partial<Schemas['ListingDropped']> = {}): Schemas['ListingDropped'] {
  return { total: 0, requirements: 0, nice_to_have: 0, responsibilities: 0, benefits: 0, extra_info: 0, fields: [], ...overrides };
}

/** Sets a field's whole value at once (typing key by key re-renders a big form for every key). */
export function fill(element: HTMLElement, value: string): void {
  fireEvent.change(element, { target: { value } });
}
