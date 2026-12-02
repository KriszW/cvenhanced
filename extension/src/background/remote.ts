// What the backend knows about a listing, and the commands of the panel's tracker and CV
// section: the jobs and tailoring endpoints (docs/design.md, "Job listings…" and "Tailoring…"),
// mapped to the small views the panel shows. Every call goes through send() (api.ts).
import type { components } from '../shared/api/schema.gen';
import type { ListingCapture } from '../shared/listing';
import {
  ExtensionError,
  type CvTemplateId,
  type ListingStatus,
  type ListingStatusOrigin,
  type MatchPreviewView,
  type SavedListing,
  type TailoringResult,
  type TailoringStatus,
  type TailoringView,
} from '../shared/messages';
import { send, sendNoContent, type Backend } from './api';

type Schemas = components['schemas'];

/** Per-call limits. AI calls may take minutes (90 s per attempt, retries; the proxy allows 300 s). */
export const TIMEOUTS = { read: 15_000, write: 30_000, export: 120_000, ai: 300_000 } as const;

const timeout = (ms: number): AbortSignal => AbortSignal.timeout(ms);

/** How many bullet points of the tailored CV the panel previews. */
export const PREVIEW_HIGHLIGHTS = 3;

export function toSavedListing(listing: Schemas['ListingSummary'] | Schemas['Listing']): SavedListing {
  // A summary names who set the status; a whole listing says it in its history's newest entry. An
  // older backend says neither: the owner's own move.
  const origin = 'status_history' in listing ? listing.status_history.at(-1)?.origin : listing.status_origin;
  return { id: listing.id, status: listing.status, appliedAt: listing.applied_at, statusOrigin: origin ?? 'manual' };
}

/** The first bullet points of the work experience, in the tailored CV's order (none when work is hidden). */
export function topHighlights(document: Schemas['CvDocument'] | undefined, max = PREVIEW_HIGHLIGHTS): string[] {
  if (document === undefined || document.layout.hidden_sections.includes('work')) return [];
  const out: string[] = [];
  for (const item of document.work) {
    for (const highlight of item.highlights) {
      if (out.length >= max) return out;
      if (highlight.trim() !== '') out.push(highlight.trim());
    }
  }
  return out;
}

export function webUrlOf(backendUrl: string, tailoringId: string): string {
  return `${backendUrl}/tailoring?id=${encodeURIComponent(tailoringId)}`;
}

function resultOf(tailoring: Schemas['Tailoring']): TailoringResult | null {
  if (tailoring.status !== 'ready' || tailoring.match === undefined) return null;
  const { match } = tailoring;
  return {
    score: match.score,
    matchedKeywords: match.matched_keywords,
    missingKeywords: match.missing_keywords,
    requirements: match.requirement_coverage.map((r) => ({ requirement: r.requirement, covered: r.covered })),
    notes: match.notes,
    revertedChanges: tailoring.honesty_report?.rejected_changes.length ?? 0,
    headline: tailoring.document?.basics.headline ?? '',
    summary: tailoring.document?.basics.summary ?? '',
    highlights: topHighlights(tailoring.document),
  };
}

export function toTailoringView(tailoring: Schemas['Tailoring'], backendUrl: string): TailoringView {
  const letter = tailoring.cover_letter;
  return {
    id: tailoring.id,
    listingId: tailoring.listing_id,
    status: tailoring.status,
    errorCode: tailoring.error_code ?? null,
    language: tailoring.language,
    templateId: tailoring.template_id,
    targetPages: tailoring.target_pages ?? null,
    pageCount: tailoring.page_count ?? null,
    result: resultOf(tailoring),
    coverLetter:
      letter === undefined
        ? null
        : { status: letter.status, errorCode: letter.error_code ?? null, available: letter.revision >= 1 && letter.content !== undefined },
    webUrl: webUrlOf(backendUrl, tailoring.id),
  };
}

/** A summary is enough while nothing is ready (no result to show). */
export function summaryView(summary: Schemas['TailoringSummary'], backendUrl: string): TailoringView {
  return {
    id: summary.id,
    listingId: summary.listing_id,
    status: summary.status,
    errorCode: summary.error_code ?? null,
    language: summary.language,
    templateId: summary.template_id,
    targetPages: summary.target_pages ?? null,
    pageCount: null,
    result: null,
    coverLetter: summary.cover_letter_status === undefined ? null : { status: summary.cover_letter_status, errorCode: null, available: false },
    webUrl: webUrlOf(backendUrl, summary.id),
  };
}

export function toMatchPreview(preview: Schemas['MatchPreview']): MatchPreviewView {
  return {
    score: preview.score,
    keywords: preview.keywords,
    matchedKeywords: preview.matched_keywords,
    missingKeywords: preview.missing_keywords,
  };
}

export const isInFlight = (status: TailoringStatus | undefined): boolean => status === 'pending' || status === 'running';

// ---- calls -----------------------------------------------------------------------------------

export async function lookupListing({ client }: Backend, capture: ListingCapture): Promise<SavedListing | null> {
  const query = capture.canonical_url === undefined ? { url: capture.url } : { url: capture.url, canonical_url: capture.canonical_url };
  const data = await send(() => client.GET('/api/v1/jobs/listings/lookup', { params: { query }, signal: timeout(TIMEOUTS.read) }));
  return data.listing === undefined ? null : toSavedListing(data.listing);
}

/** The saved listing of a page address (the page the owner came from), or null. */
export async function lookupByUrl({ client }: Backend, url: string): Promise<{ id: string; title: string; company: string } | null> {
  const data = await send(() => client.GET('/api/v1/jobs/listings/lookup', { params: { query: { url } }, signal: timeout(TIMEOUTS.read) }));
  return data.listing === undefined ? null : { id: data.listing.id, title: data.listing.title, company: data.listing.company };
}

/** POST the capture (with the user's edits): a new listing, or the saved one merged. */
export async function saveListing({ client }: Backend, capture: ListingCapture): Promise<SavedListing> {
  const data = await send(() => client.POST('/api/v1/jobs/listings', { body: capture, signal: timeout(TIMEOUTS.write) }));
  return toSavedListing(data.listing);
}

/** One saved listing by its id (its status), or null when the backend no longer has it. */
export async function getListing({ client }: Backend, listingId: string): Promise<(SavedListing & { title: string; company: string }) | null> {
  try {
    const data = await send(() => client.GET('/api/v1/jobs/listings/{id}', { params: { path: { id: listingId } }, signal: timeout(TIMEOUTS.read) }));
    return { ...toSavedListing(data), title: data.title, company: data.company };
  } catch (error) {
    if (isStatus(error, 'LISTING_NOT_FOUND')) return null;
    throw error;
  }
}

export interface StatusChange {
  status: ListingStatus;
  /** When it happened (RFC 3339); left out: now. */
  at?: string;
  /** Who made it (A-09): the owner's click in the extension, or the extension by itself. */
  origin: Extract<ListingStatusOrigin, 'extension_auto' | 'extension_manual'>;
}

/**
 * Moves a listing in the tracker. A backend from before origins existed refuses the field
 * (VALIDATION_FAILED); the move is then sent again without it.
 */
export async function changeStatus({ client }: Backend, listingId: string, change: StatusChange): Promise<void> {
  const body: Schemas['ChangeListingStatus'] = { status: change.status, restore: false, origin: change.origin };
  if (change.at !== undefined) body.at = change.at;
  const post = (payload: Schemas['ChangeListingStatus']) =>
    sendNoContent(() => client.POST('/api/v1/jobs/listings/{id}/status', { params: { path: { id: listingId } }, body: payload, signal: timeout(TIMEOUTS.write) }));
  try {
    await post(body);
  } catch (error) {
    if (!isStatus(error, 'VALIDATION_FAILED')) throw error;
    const { origin: _origin, ...older } = body;
    await post(older);
  }
}

/** The panel's "Mark as applied": the owner's click in the extension, now. */
export async function markApplied(backend: Backend, listingId: string): Promise<void> {
  await changeStatus(backend, listingId, { status: 'applied', origin: 'extension_manual' });
}

export async function getTailoring(backend: Backend, tailoringId: string): Promise<TailoringView> {
  return toTailoringView(await getTailoringRaw(backend, tailoringId), backend.backendUrl);
}

export async function getTailoringRaw({ client }: Backend, tailoringId: string): Promise<Schemas['Tailoring']> {
  return send(() => client.GET('/api/v1/tailorings/{id}', { params: { path: { id: tailoringId } }, signal: timeout(TIMEOUTS.read) }));
}

/** The listing's newest tailoring (the full one when it is ready), or null. */
export async function latestTailoring(backend: Backend, listingId: string): Promise<TailoringView | null> {
  const page = await send(() =>
    backend.client.GET('/api/v1/tailorings', { params: { query: { listing_id: listingId, limit: 1 } }, signal: timeout(TIMEOUTS.read) }),
  );
  const [summary] = page.items;
  if (summary === undefined) return null;
  if (summary.status !== 'ready') return summaryView(summary, backend.backendUrl);
  return getTailoring(backend, summary.id);
}

/**
 * Starts a tailoring. A backend from before target_pages existed refuses the field
 * (VALIDATION_FAILED); the request is then sent again without it.
 */
export async function createTailoring(
  { client, backendUrl }: Backend,
  listingId: string,
  language: string | null,
  templateId: CvTemplateId | null,
  targetPages: number | null = null,
): Promise<TailoringView> {
  const body: Schemas['CreateTailoring'] = { listing_id: listingId };
  if (language !== null) body.language = language;
  if (templateId !== null) body.template_id = templateId;
  if (targetPages !== null) body.target_pages = targetPages;
  const post = (payload: Schemas['CreateTailoring']) =>
    send(() => client.POST('/api/v1/tailorings', { body: payload, signal: timeout(TIMEOUTS.write) }));
  let data: Schemas['Tailoring'];
  try {
    data = await post(body);
  } catch (error) {
    if (targetPages === null || !isStatus(error, 'VALIDATION_FAILED')) throw error;
    const { target_pages: _targetPages, ...older } = body;
    data = await post(older);
  }
  return toTailoringView(data, backendUrl);
}

export async function retryTailoring({ client, backendUrl }: Backend, tailoringId: string): Promise<TailoringView> {
  const data = await send(() =>
    client.POST('/api/v1/tailorings/{id}/retry', { params: { path: { id: tailoringId } }, signal: timeout(TIMEOUTS.write) }),
  );
  return toTailoringView(data, backendUrl);
}

/** Starts a cover letter (the backend's defaults: formal, medium). */
export async function createCoverLetter({ client }: Backend, tailoringId: string): Promise<void> {
  await send(() =>
    client.POST('/api/v1/tailorings/{id}/cover-letter', { params: { path: { id: tailoringId } }, body: {}, signal: timeout(TIMEOUTS.write) }),
  );
}

export async function matchPreview({ client }: Backend, listingId: string): Promise<MatchPreviewView> {
  const data = await send(() =>
    client.GET('/api/v1/tailorings/match-preview', { params: { query: { listing_id: listingId } }, signal: timeout(TIMEOUTS.read) }),
  );
  return toMatchPreview(data);
}

export async function aiConfigured({ client }: Backend): Promise<boolean> {
  const info = await send(() => client.GET('/api/v1/info', { signal: timeout(TIMEOUTS.read) }));
  return info.ai_configured;
}

export interface ExtractInput {
  url: string;
  title: string;
  text: string;
  lang: string;
  partial: ListingCapture | undefined;
}

export async function extractListing({ client }: Backend, input: ExtractInput): Promise<Schemas['ListingExtraction']> {
  const body: Schemas['ListingExtractRequest'] = { url: input.url, page_text: input.text };
  if (input.title !== '') body.page_title = input.title;
  if (input.lang !== '') body.html_lang = input.lang;
  if (input.partial !== undefined) body.partial = input.partial;
  return send(() => client.POST('/api/v1/jobs/extract', { body, signal: timeout(TIMEOUTS.ai) }));
}

/** Whether an error is the backend's answer with this status name. */
export function isStatus(error: unknown, statusName: string): boolean {
  return error instanceof ExtensionError && error.code === 'api' && error.statusName === statusName;
}
