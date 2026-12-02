import type { CvSuggestion, SearchTerm, SearchTermKind } from './queries';

/** Limits matching SearchProfileUpdate in service/api/openapi.yaml. */
export const MAX_TERMS = 50;
export const MAX_TERM_LENGTH = 100;

export function termKey(term: string): string {
  return term.trim().split(/\s+/).join(' ').toLocaleLowerCase();
}

export type AddResult =
  | { ok: true; terms: SearchTerm[] }
  | { ok: false; reason: 'empty' | 'duplicate' | 'tooLong' | 'full' };

export function addTerm(terms: readonly SearchTerm[], term: string, kind: SearchTermKind): AddResult {
  const clean = term.trim().split(/\s+/).join(' ');
  if (clean === '') return { ok: false, reason: 'empty' };
  if (clean.length > MAX_TERM_LENGTH) return { ok: false, reason: 'tooLong' };
  if (terms.some((t) => termKey(t.term) === termKey(clean))) return { ok: false, reason: 'duplicate' };
  if (terms.length >= MAX_TERMS) return { ok: false, reason: 'full' };
  return { ok: true, terms: [...terms, { term: clean, kind }] };
}

export function removeTerm(terms: readonly SearchTerm[], index: number): SearchTerm[] {
  return terms.filter((_, i) => i !== index);
}

export function toggleKind(terms: readonly SearchTerm[], index: number): SearchTerm[] {
  return terms.map((t, i) => (i === index ? { ...t, kind: t.kind === 'role' ? 'skill' : 'role' } : t));
}

export function sameTerms(a: readonly SearchTerm[], b: readonly SearchTerm[]): boolean {
  return a.length === b.length && a.every((t, i) => t.term === b[i]?.term && t.kind === b[i].kind);
}

export function isPresent(terms: readonly SearchTerm[], suggestion: CvSuggestion): boolean {
  return suggestion.in_profile || terms.some((t) => termKey(t.term) === termKey(suggestion.term));
}

export function addSuggestions(
  terms: readonly SearchTerm[],
  chosen: readonly SearchTerm[],
): { terms: SearchTerm[]; added: number } {
  let out = [...terms];
  let added = 0;
  for (const c of chosen) {
    const result = addTerm(out, c.term, c.kind);
    if (result.ok) {
      out = result.terms;
      added++;
    }
  }
  return { terms: out, added };
}
