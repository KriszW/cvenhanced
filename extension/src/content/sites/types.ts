// What every site extractor provides, and the shared steps they use.
import type { ListingSource } from '../../shared/listing';
import type { ListingDraft } from '../draft';
import { splitSections, type Sections } from '../sections';
import { collectBlocks, elementToText } from '../text';

export interface SiteExtractor {
  source: Exclude<ListingSource, 'generic'>;
  /** The hostname belongs to the site. */
  host: (hostname: string) => boolean;
  /** The URL is a job view: a cheap check before any DOM work. */
  isJobUrl: (url: URL) => boolean;
  /** The site renders the listing after load or swaps it without a page load. */
  spa: boolean;
  /** A draft, or null when the page does not hold the site's listing markup (yet). */
  extract: (doc: Document, url: URL, deadline: number) => ListingDraft | null;
}

/** Description text and sections of a description element. */
export function describe(root: Element | null, deadline: number): ListingDraft {
  if (!root) return {};
  return { description_text: elementToText(root), ...splitSections(collectBlocks(root, deadline)) };
}

/** Sections of several labelled parts of a page (e.g. one element per section). */
export function describeParts(
  parts: readonly { root: Element | null; section?: keyof Omit<Sections, 'extra_info'> }[],
  deadline: number,
): ListingDraft {
  const texts: string[] = [];
  const out: Required<Pick<ListingDraft, 'requirements' | 'nice_to_have' | 'responsibilities' | 'benefits' | 'extra_info'>> = {
    requirements: [],
    nice_to_have: [],
    responsibilities: [],
    benefits: [],
    extra_info: [],
  };
  for (const { root, section } of parts) {
    if (!root) continue;
    texts.push(elementToText(root));
    // A part that is one section (its heading sits outside it): text before any heading belongs to it.
    const split = splitSections(collectBlocks(root, deadline), section ?? null);
    for (const key of ['requirements', 'nice_to_have', 'responsibilities', 'benefits'] as const) {
      for (const item of split[key]) if (!out[key].includes(item)) out[key].push(item);
    }
    out.extra_info.push(...split.extra_info);
  }
  return { description_text: texts.join('\n\n'), ...out };
}

export const hostIs =
  (...domains: string[]) =>
  (hostname: string): boolean =>
    domains.some((d) => hostname === d || hostname.endsWith(`.${d}`));
