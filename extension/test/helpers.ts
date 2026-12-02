// Helpers for the unit tests: the synthetic fixtures (bundled by Vite as raw text) and parsing.
import type { ListingCapture } from '../src/shared/listing';

const files = import.meta.glob<string>('./fixtures/**/*.html', { query: '?raw', import: 'default', eager: true });

export const NOW = new Date('2026-11-28T10:00:00Z');

export function fixture(path: string): string {
  const html = files[`./fixtures/${path}`];
  if (html === undefined) throw new Error(`no fixture ${path}`);
  return html;
}

export function parse(html: string): Document {
  return new DOMParser().parseFromString(html, 'text/html');
}

export function fixtureDoc(path: string): Document {
  return parse(fixture(path));
}

/** A capture without its long description, for readable failure messages. */
export function summary(capture: ListingCapture | null): unknown {
  if (capture === null) return null;
  const { description_text: description, ...rest } = capture;
  return { ...rest, description_text: `${description.slice(0, 80)}…` };
}
