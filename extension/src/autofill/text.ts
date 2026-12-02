// Text as the autofill script compares it, the way the backend's planner does: folded (lower
// case, accents removed, ß as ss) and cut into words of letters and digits. Attribute values
// (name, id) are also cut at camelCase humps, underscores, dashes and brackets.

/** Lower-cases and removes accents: "Vezetéknév" → "vezeteknev", "Straße" → "strasse". */
export function fold(text: string): string {
  return text.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replace(/ß/g, 'ss');
}

/** The folded words of a text. */
export function words(text: string): string[] {
  return fold(text).split(/[^\p{L}\p{N}]+/u).filter((w) => w !== '');
}

/** The words of an attribute value: "jobApplication[first_name]" → job, application, first, name. */
export function attrWords(text: string): string[] {
  return words(text.replace(/([\p{Ll}\p{N}])(\p{Lu})/gu, '$1 $2').replace(/[^\p{L}]+/gu, ' '));
}

/** The folded words joined by single spaces. */
export function normalise(text: string): string {
  return words(text).join(' ');
}

/** One line of visible text: whitespace collapsed, trimmed, cut at `max` characters. */
export function oneLine(text: string | null | undefined, max: number): string {
  const line = (text ?? '').replace(/\s+/g, ' ').trim();
  return line.length > max ? line.slice(0, max).trimEnd() : line;
}

/** A label without the marks of a required field ("First name *", "Email (required)"). */
export function cleanLabel(text: string, max: number): string {
  return oneLine(
    text
      .replace(/\(\s*(required|kötelező|pflicht(feld)?|erforderlich)\s*\)/gi, ' ')
      .replace(/(^|\s)[*✱∗]+(?=\s|$)/g, ' ')
      .replace(/\s*[*✱∗]+\s*$/g, '')
      .replace(/\s*[:：]\s*$/, ''),
    max,
  );
}

type PatternKind = 'anywhere' | 'whole' | 'allOf';

interface PatternWord {
  text: string;
  prefix: boolean;
}

/**
 * A phrase looked for in a text's words, written like the backend's: "first name" (the words in
 * a row, anywhere), "=name" (the whole text), "years+experience" (every word, any order); a word
 * ending in "*" matches every word starting with it.
 */
export interface Pattern {
  kind: PatternKind;
  words: PatternWord[];
}

export function pattern(spec: string): Pattern {
  let rest = spec;
  let kind: PatternKind = 'anywhere';
  if (rest.startsWith('=')) {
    kind = 'whole';
    rest = rest.slice(1);
  }
  let separator = ' ';
  if (rest.includes('+')) {
    kind = 'allOf';
    separator = '+';
  }
  const out: PatternWord[] = [];
  for (const part of rest.split(separator)) {
    const prefix = part.endsWith('*');
    const parts = words(prefix ? part.slice(0, -1) : part);
    parts.forEach((text, i) => out.push({ text, prefix: prefix && i === parts.length - 1 }));
  }
  return { kind, words: out };
}

export const patterns = (...specs: string[]): Pattern[] => specs.map(pattern);

const wordMatches = (p: PatternWord, word: string): boolean => (p.prefix ? word.startsWith(p.text) : word === p.text);

export function matches(p: Pattern, text: readonly string[]): boolean {
  if (p.words.length === 0) return false;
  if (p.kind === 'whole') return text.length === p.words.length && p.words.every((w, i) => wordMatches(w, text[i] ?? ''));
  if (p.kind === 'allOf') return p.words.every((w) => text.some((word) => wordMatches(w, word)));
  for (let i = 0; i + p.words.length <= text.length; i++) {
    if (p.words.every((w, j) => wordMatches(w, text[i + j] ?? ''))) return true;
  }
  return false;
}

export function anyMatch(list: readonly Pattern[], text: readonly string[]): boolean {
  return text.length > 0 && list.some((p) => matches(p, text));
}
