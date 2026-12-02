// "Fill application" in the service worker (A-03, D-15 to D-17): the only part of the autofill
// that talks to the backend (D-26). On the owner's click it injects the autofill script into
// every frame of the tab it may reach (chrome.scripting; activeTab after the toolbar click, or
// the site's host access the owner granted), collects the frames' form fields, asks
// POST /api/v1/autofill/plans for a plan, fetches the files to attach with the token
// (GET /api/v1/autofill/files/{kind}), hands each frame its fills, and keeps the counts for the
// panel and the bar. "Save answers" collects the owner's answers and posts them to
// /api/v1/autofill/answers/learn. Nothing here ever submits a form.
import {
  addCounts,
  FORM_LIMITS,
  NO_COUNTS,
  originPattern,
  pageAddress,
  REVIEW_CONFIDENCE,
  type AutofillListing,
  type AutofillRunView,
  type AutofillView,
  type BarAction,
  type BarNote,
  type FieldFill,
  type FilePayload,
  type Fill,
  type FillCounts,
  type FillPlan,
  type FormField,
  type FrameScan,
  type LearnItem,
} from '../shared/autofill';
import type { components } from '../shared/api/schema.gen';
import type { ListingCapture } from '../shared/listing';
import { callAutofill, callContent, ExtensionError, LANGUAGE_TAG_PATTERN, broadcast, type Language } from '../shared/messages';
import { languageFromBrowser } from '../shared/settings';
import { sensitiveCategory } from '../autofill/sensitive';
import { requireBackend, send, statusNameOf, toExtensionError, type Backend } from './api';
import { base64Of, safeDownloadName } from './download';
import { isStatus, TIMEOUTS } from './remote';
import {
  readAutofill,
  readConfig,
  readRemembered,
  readTab,
  removeAutofill,
  removeRemembered,
  writeAutofill,
  writeRemembered,
  type AutofillFrame,
  type AutofillSession,
} from './storage';

type Schemas = components['schemas'];

/** A remembered listing is used for this long after the panel showed it. */
export const REMEMBER_MS = 2 * 60 * 60 * 1000;
/** How long one frame may take to answer a scan, a fill (custom dropdowns wait), or anything else. */
const FRAME_TIMEOUTS = { scan: 8_000, apply: 90_000, other: 8_000 } as const;
/** A file over this size is not handed to a page. */
export const MAX_FILE_BYTES = 10 * 1024 * 1024;
/** While a long call runs, an extension API call this often keeps the worker awake. */
const KEEP_ALIVE_MS = 20_000;

/** Which file an `attach_file` fill takes: the CV, or (backends that know it) the cover letter. */
export type AttachKind = 'cv' | 'cover_letter';

export function attachKindOf(fill: Fill): AttachKind {
  const kind = (fill as Fill & { file_kind?: string }).file_kind;
  return kind === 'cover_letter' ? 'cover_letter' : 'cv';
}

interface FileRequest {
  kind: string;
  query: { listing_id?: string; tailoring_id?: string };
  filename: string;
}

/**
 * Where to fetch the file of one attach kind. The CV: the plan's `file` (the tailored CV or the
 * main CV). The cover letter: the plan's `cover_letter_file`, on backends that plan it. New kinds
 * plug in here.
 */
export function fileRequestFor(plan: FillPlan, kind: AttachKind): FileRequest | null {
  if (kind === 'cv') {
    const file = plan.file;
    if (file === undefined) return null;
    const query = file.tailoring_id !== undefined ? { tailoring_id: file.tailoring_id } : plan.listing_id !== undefined ? { listing_id: plan.listing_id } : {};
    return { kind: file.kind, query, filename: file.filename };
  }
  const letter = (plan as FillPlan & { cover_letter_file?: { tailoring_id: string; filename: string } }).cover_letter_file;
  if (letter === undefined) return null;
  return { kind: 'cover_letter', query: { tailoring_id: letter.tailoring_id }, filename: letter.filename };
}

/** A plan's fill as one frame applies it: no value for a sensitive field, ever (D-17). */
export function toFieldFill(fill: Fill, localKey: string): FieldFill {
  if (fill.sensitive) {
    return { key: localKey, action: 'skip', source: 'none', review: false, sensitive: true, ...(fill.reason_code === undefined ? {} : { reason: fill.reason_code }) };
  }
  const out: FieldFill = {
    key: localKey,
    action: fill.action,
    source: fill.source,
    review: fill.needs_review || fill.source === 'ai_draft' || fill.confidence < REVIEW_CONFIDENCE,
    sensitive: false,
  };
  if (fill.value !== undefined) out.value = fill.value;
  if (fill.option_value !== undefined) out.optionValue = fill.option_value;
  if (fill.option_values !== undefined) out.optionValues = fill.option_values;
  if (fill.checked !== undefined) out.checked = fill.checked;
  if (fill.reason_code !== undefined) out.reason = fill.reason_code;
  if (fill.action === 'attach_file') out.fileKind = attachKindOf(fill);
  return out;
}

// ---- checking what frames send -----------------------------------------------------------------

const FIELD_TYPES = new Set(['text', 'email', 'tel', 'url', 'number', 'date', 'month', 'textarea', 'select', 'radio', 'checkbox', 'checkbox_group', 'file', 'combobox', 'other']);
const cut = (value: unknown, max: number): string | undefined => (typeof value === 'string' && value.trim() !== '' ? value.slice(0, max) : undefined);

/** A frame's field in the contract's limits, or null when it is not one (a frame is a web page). */
export function cleanField(raw: unknown, key: string): FormField | null {
  if (typeof raw !== 'object' || raw === null) return null;
  const f = raw as Record<string, unknown>;
  if (typeof f.type !== 'string' || !FIELD_TYPES.has(f.type)) return null;
  const field: FormField = {
    key,
    label: typeof f.label === 'string' ? f.label.slice(0, FORM_LIMITS.label) : '',
    type: f.type as FormField['type'],
    required: f.required === true,
  };
  const optional: [keyof FormField, number][] = [
    ['name', FORM_LIMITS.attr],
    ['id_attr', FORM_LIMITS.attr],
    ['placeholder', FORM_LIMITS.attr],
    ['aria_label', FORM_LIMITS.ariaLabel],
    ['help_text', FORM_LIMITS.helpText],
    ['section_heading', FORM_LIMITS.sectionHeading],
    ['current_value', FORM_LIMITS.currentValue],
    ['autocomplete_attr', FORM_LIMITS.autocomplete],
    ['accept', FORM_LIMITS.accept],
  ];
  for (const [name, max] of optional) {
    const value = cut(f[name], max);
    if (value !== undefined) (field as unknown as Record<string, string>)[name] = value;
  }
  if (typeof f.max_length === 'number' && Number.isInteger(f.max_length) && f.max_length >= 1) field.max_length = Math.min(f.max_length, 1_000_000);
  if (Array.isArray(f.options)) {
    const options = f.options
      .slice(0, FORM_LIMITS.options)
      .filter((o): o is { value: string; label: string } => typeof o === 'object' && o !== null && typeof (o as { value?: unknown }).value === 'string' && typeof (o as { label?: unknown }).label === 'string')
      .map((o) => ({ value: o.value.slice(0, FORM_LIMITS.optionText), label: o.label.slice(0, FORM_LIMITS.optionText) }));
    if (options.length > 0) field.options = options;
  }
  return field;
}

// ---- small helpers ----------------------------------------------------------------------------

async function withTimeout<T>(work: Promise<T>, ms: number): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      work,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => {
          reject(new ExtensionError('tab_unavailable'));
        }, ms);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

async function keepingAwake<T>(work: Promise<T>): Promise<T> {
  const interval = setInterval(() => {
    void chrome.runtime.getPlatformInfo().catch(() => undefined);
  }, KEEP_ALIVE_MS);
  try {
    return await work;
  } finally {
    clearInterval(interval);
  }
}

async function uiLanguage(): Promise<Language> {
  const config = await readConfig();
  return config.language ?? languageFromBrowser(chrome.i18n.getUILanguage());
}

function originOf(url: string): string | null {
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? parsed.origin : null;
  } catch {
    return null;
  }
}

async function changed(tabId: number): Promise<void> {
  await broadcast('event/autofillChanged', { tabId });
}

// ---- the listing a fill is for -----------------------------------------------------------------

/**
 * The panel showed a saved listing in this tab: a fill there, or on its application page (same
 * site, or the site its apply link points to), is for it.
 */
export async function rememberListing(tabId: number, listing: AutofillListing, capture: ListingCapture): Promise<void> {
  const origins = [capture.url, capture.canonical_url, capture.apply_url].flatMap((url) => (url === undefined ? [] : (originOf(url) ?? [])));
  await writeRemembered(tabId, { listing, at: Date.now(), origins: [...new Set(origins)], inherited: false });
}

/** A tab opened from another one (an "Apply" link in a new tab) takes over what that tab remembered. */
export async function inheritListing(tabId: number, openerTabId: number | undefined): Promise<void> {
  if (openerTabId === undefined) return;
  const remembered = await readRemembered(openerTabId);
  if (remembered !== undefined && Date.now() - remembered.at < REMEMBER_MS) await writeRemembered(tabId, { ...remembered, inherited: true });
}

export async function forgetTab(tabId: number): Promise<void> {
  await removeRemembered(tabId);
  await removeAutofill(tabId);
}

/** The remembered listing when it belongs to the page now shown (its site, or a tab opened from it). */
async function rememberedListing(tabId: number, pageUrl: string | null): Promise<AutofillListing | null> {
  const remembered = await readRemembered(tabId);
  if (remembered === undefined) return null;
  if (Date.now() - remembered.at >= REMEMBER_MS) {
    await removeRemembered(tabId);
    return null;
  }
  const origin = pageUrl === null ? null : originOf(pageUrl);
  return remembered.inherited || (origin !== null && remembered.origins.includes(origin)) ? remembered.listing : null;
}

/** The saved listing the panel showed in this tab (or its opener) when the page belongs to it: what a sent application is for, too. */
export function rememberedFor(tabId: number, pageUrl: string): Promise<AutofillListing | null> {
  return rememberedListing(tabId, pageUrl);
}

async function lookupByUrl({ client }: Backend, url: string, canonical?: string): Promise<AutofillListing | null> {
  const query = canonical === undefined ? { url } : { url, canonical_url: canonical };
  const data = await send(() => client.GET('/api/v1/jobs/listings/lookup', { params: { query }, signal: AbortSignal.timeout(TIMEOUTS.read) }));
  const listing = data.listing;
  return listing === undefined ? null : { id: listing.id, title: listing.title, company: listing.company };
}

/**
 * The listing a fill is for: the tab's own listing when it is saved (a listing page with its
 * form), else the one the panel showed before the application page (this tab or its opener),
 * else the listing the page was reached from (its referrer).
 */
async function listingFor(backend: Backend, tabId: number, pageUrl: string, referrer: string): Promise<AutofillListing | null> {
  const entry = await readTab(tabId);
  if (entry?.capture.url === pageUrl) {
    try {
      const found = await lookupByUrl(backend, entry.capture.url, entry.capture.canonical_url);
      if (found !== null) return found;
    } catch {
      // The plan goes ahead without it.
    }
  }
  const remembered = await rememberedListing(tabId, pageUrl);
  if (remembered !== null) return remembered;
  if (referrer !== '') {
    try {
      return await lookupByUrl(backend, referrer);
    } catch {
      return null;
    }
  }
  return null;
}

// ---- the views --------------------------------------------------------------------------------

function totals(frames: AutofillFrame[]): FillCounts {
  return frames.reduce((sum, f) => addCounts(sum, f.counts), { ...NO_COUNTS });
}

/** Whether the tab still shows the documents of its last fill (a navigation drops them). */
async function liveSession(tabId: number): Promise<AutofillSession | null> {
  const session = await readAutofill(tabId);
  if (session === undefined) return null;
  const [first] = session.frames;
  if (first === undefined) return session;
  try {
    const { alive } = await withTimeout(callAutofill(tabId, first.documentId, 'autofill/ping', { runId: session.view.runId }), FRAME_TIMEOUTS.other);
    if (alive) return session;
  } catch {
    // The document is gone.
  }
  await removeAutofill(tabId);
  return null;
}

export async function autofillView(tabId: number, blocked: string[] = []): Promise<AutofillView> {
  const config = await readConfig();
  const session = await liveSession(tabId);
  return {
    paired: config.token !== undefined,
    backendUrl: config.backendUrl,
    listing: session?.view.listing ?? (await rememberedListing(tabId, await pageUrlOf(tabId))),
    run: session?.view ?? null,
    blocked,
  };
}

async function requireSession(tabId: number): Promise<AutofillSession> {
  const session = await liveSession(tabId);
  if (session === null) throw new ExtensionError('no_fill');
  return session;
}

async function updateBar(tabId: number, session: AutofillSession, note: BarNote | null): Promise<void> {
  if (session.barDocumentId === null || session.barClosed || session.view.undone) return;
  try {
    const { colorScheme } = await readConfig();
    await withTimeout(
      callAutofill(tabId, session.barDocumentId, 'autofill/bar', { runId: session.view.runId, counts: session.view.counts, language: await uiLanguage(), colorScheme, note }),
      FRAME_TIMEOUTS.other,
    );
  } catch {
    // The frame is gone; the panel still shows the counts.
  }
}

// ---- fill -------------------------------------------------------------------------------------

interface ScannedFrame {
  frameId: number;
  documentId: string;
  scan: FrameScan;
}

/** Injects the autofill script into every frame the extension may reach; null when not even the page itself. */
async function inject(tabId: number): Promise<{ frameId: number; documentId: string }[] | null> {
  let results: chrome.scripting.InjectionResult[];
  try {
    results = await chrome.scripting.executeScript({ target: { tabId, allFrames: true }, files: ['autofill.js'] });
  } catch {
    return null;
  }
  return results
    .filter((r): r is chrome.scripting.InjectionResult & { documentId: string } => typeof r.documentId === 'string')
    .map((r) => ({ frameId: r.frameId, documentId: r.documentId }))
    .sort((a, b) => a.frameId - b.frameId);
}

/** The page's address from the detector's content script (it is on every page), for asking for access. */
async function pageUrlOf(tabId: number): Promise<string | null> {
  try {
    const { url } = await callContent(tabId, 'content/ping', {});
    return url;
  } catch {
    return null;
  }
}

async function scanFrames(tabId: number, frames: { frameId: number; documentId: string }[], overwrite: boolean): Promise<ScannedFrame[]> {
  const settled = await Promise.allSettled(
    frames.map(async (frame) => ({ ...frame, scan: await withTimeout(callAutofill(tabId, frame.documentId, 'autofill/scan', { overwrite }), FRAME_TIMEOUTS.scan) })),
  );
  return settled.flatMap((s) => (s.status === 'fulfilled' && typeof s.value.scan.url === 'string' ? [s.value] : []));
}

async function fetchFile(backend: Backend, request: FileRequest): Promise<FilePayload> {
  let result;
  try {
    result = await backend.client.GET('/api/v1/autofill/files/{kind}', {
      params: { path: { kind: request.kind as Schemas['FillFileKind'] }, query: request.query },
      parseAs: 'arrayBuffer',
      signal: AbortSignal.timeout(TIMEOUTS.export),
    });
  } catch (error) {
    throw toExtensionError(error);
  }
  const { data, error, response } = result;
  if (!response.ok) throw new ExtensionError('api', statusNameOf(response, error));
  if (data === undefined || !(response.headers.get('Content-Type') ?? '').startsWith('application/pdf')) throw new ExtensionError('download_failed');
  if (data.byteLength > MAX_FILE_BYTES) throw new ExtensionError('download_too_large');
  return { kind: '', name: safeDownloadName(request.filename, 'pdf', 'CV'), type: 'application/pdf', base64: base64Of(new Uint8Array(data)) };
}

async function createPlan(backend: Backend, body: Schemas['CreateFillPlan']): Promise<FillPlan> {
  return keepingAwake(send(() => backend.client.POST('/api/v1/autofill/plans', { body, signal: AbortSignal.timeout(TIMEOUTS.ai) })));
}

function chooseBarFrame(frames: ScannedFrame[], counts: Map<string, number>): string | null {
  const top = frames.find((f) => f.frameId === 0);
  if (top !== undefined) return top.documentId;
  let best: string | null = null;
  let most = 0;
  for (const f of frames) {
    const n = counts.get(f.documentId) ?? 0;
    if (n > most) {
      most = n;
      best = f.documentId;
    }
  }
  return best;
}

/**
 * "Fill application": scan, plan, attach, fill and mark. Answers the panel's view; `blocked` names
 * the origins to ask the owner for when the page itself may not be read.
 */
export async function fillTab(tabId: number, overwrite: boolean): Promise<AutofillView> {
  const backend = await requireBackend();
  const injected = await inject(tabId);
  if (injected === null || injected.length === 0) {
    const url = await pageUrlOf(tabId);
    const pattern = url === null ? null : originPattern(url);
    if (pattern === null) throw new ExtensionError('tab_unavailable');
    return autofillView(tabId, [pattern]);
  }
  const frames = await scanFrames(tabId, injected, overwrite);
  const top = frames.find((f) => f.frameId === 0) ?? frames[0];
  if (top === undefined) throw new ExtensionError('tab_unavailable');

  // Child frames the extension could not reach (another site's frame without host access).
  const reached = new Set(frames.map((f) => originOf(f.scan.url)));
  const unreachable = [...new Set(frames.flatMap((f) => f.scan.childFrames))]
    .filter((origin) => !reached.has(origin))
    .flatMap((origin) => originPattern(`${origin}/`) ?? []);

  // The fields of all frames, under keys that say which frame: "f<frame>.<key>".
  const fields: FormField[] = [];
  const owners = new Map<string, { documentId: string; key: string }>();
  const fieldCount = new Map<string, number>();
  let truncated = 0;
  let kept = 0;
  frames.forEach((frame, index) => {
    kept += frame.scan.kept;
    truncated += frame.scan.truncated;
    const list = Array.isArray(frame.scan.fields) ? frame.scan.fields : [];
    for (const raw of list) {
      const localKey = typeof (raw as { key?: unknown }).key === 'string' ? (raw as { key: string }).key.slice(0, 100) : '';
      const key = `f${String(index)}.${localKey}`;
      const field = localKey === '' || owners.has(key) ? null : cleanField(raw, key);
      if (field === null) continue;
      if (fields.length >= FORM_LIMITS.fields) {
        truncated++;
        continue;
      }
      fields.push(field);
      owners.set(key, { documentId: frame.documentId, key: localKey });
      fieldCount.set(frame.documentId, (fieldCount.get(frame.documentId) ?? 0) + 1);
    }
  });
  if (fields.length === 0) {
    if (unreachable.length > 0) return autofillView(tabId, unreachable);
    throw new ExtensionError('no_form');
  }

  const pageUrl = pageAddress(top.scan.url);
  if (pageUrl === null) throw new ExtensionError('tab_unavailable');
  const withFields = frames.find((f) => (fieldCount.get(f.documentId) ?? 0) > 0) ?? top;
  const language = [withFields.scan.lang, top.scan.lang].find((l) => typeof l === 'string' && l.length <= 35 && LANGUAGE_TAG_PATTERN.test(l)) ?? '';
  let listing = await listingFor(backend, tabId, top.scan.url, top.scan.referrer);
  const body: Schemas['CreateFillPlan'] = { page_url: pageUrl, page_title: top.scan.title.slice(0, FORM_LIMITS.pageTitle), fields };
  if (language !== '') body.language = language;
  if (listing !== null) body.listing_id = listing.id;
  let plan: FillPlan;
  try {
    plan = await createPlan(backend, body);
  } catch (error) {
    // The listing was deleted since: plan without it, and forget it.
    if (listing === null || !isStatus(error, 'LISTING_NOT_FOUND')) throw error;
    await removeRemembered(tabId);
    listing = null;
    delete body.listing_id;
    plan = await createPlan(backend, body);
  }

  // The files the plan attaches, fetched once per kind with the token.
  const files = new Map<string, FilePayload>();
  let fileName: string | null = null;
  let fileError: string | null = null;
  const kinds = new Set(plan.fills.filter((f) => f.action === 'attach_file' && !f.sensitive).map(attachKindOf));
  for (const kind of kinds) {
    const request = fileRequestFor(plan, kind);
    if (request === null) continue;
    try {
      const payload = await fetchFile(backend, request);
      files.set(kind, { ...payload, kind });
      fileName = fileName === null ? payload.name : `${fileName}, ${payload.name}`;
    } catch (error) {
      const failure = toExtensionError(error);
      fileError = failure.statusName ?? failure.code;
    }
  }

  // Each frame gets its own fills (its own keys) and the files they need.
  const perFrame = new Map<string, FieldFill[]>();
  for (const fill of plan.fills) {
    const owner = owners.get(fill.key);
    if (owner === undefined) continue;
    const list = perFrame.get(owner.documentId) ?? [];
    list.push(toFieldFill(fill, owner.key));
    perFrame.set(owner.documentId, list);
  }
  const runId = crypto.randomUUID();
  const sessionFrames: AutofillFrame[] = [];
  for (const [index, frame] of frames.entries()) {
    const fills = perFrame.get(frame.documentId);
    if (fills === undefined) continue;
    const needed = new Set(fills.filter((f) => f.action === 'attach_file').map((f) => f.fileKind ?? 'cv'));
    const frameFiles = [...files.values()].filter((f) => needed.has(f.kind));
    try {
      const applied = await withTimeout(
        callAutofill(tabId, frame.documentId, 'autofill/apply', { runId, fills, files: frameFiles, overwrite }),
        FRAME_TIMEOUTS.apply,
      );
      sessionFrames.push({ documentId: frame.documentId, frameId: frame.frameId, prefix: `f${String(index)}.`, counts: applied.counts, attention: applied.attention });
    } catch {
      // A frame that went away while filling: the others still count.
    }
  }
  if (sessionFrames.length === 0) throw new ExtensionError('tab_unavailable');

  const view: AutofillRunView = {
    runId,
    counts: totals(sessionFrames),
    kept,
    truncated,
    fields: fields.length,
    aiStatus: plan.ai_status,
    fileName,
    fileError,
    unreachable,
    undone: false,
    learned: null,
    listing,
  };
  const session: AutofillSession = {
    view,
    frames: sessionFrames,
    barDocumentId: chooseBarFrame(frames, fieldCount),
    barClosed: false,
    cursor: -1,
    pageUrl,
    pageTitle: top.scan.title.slice(0, FORM_LIMITS.pageTitle),
    language,
  };
  await writeAutofill(tabId, session);
  await updateBar(tabId, session, null);
  await changed(tabId);
  return autofillView(tabId);
}

// ---- after the fill -----------------------------------------------------------------------------

/** The frames of the run and the frame showing the bar (the page itself may show it without fields of its own). */
function documentsOf(session: AutofillSession): string[] {
  const documents = session.frames.map((f) => f.documentId);
  if (session.barDocumentId !== null && !documents.includes(session.barDocumentId)) documents.push(session.barDocumentId);
  return documents;
}

async function eachFrame(session: AutofillSession, request: (documentId: string) => Promise<unknown>): Promise<void> {
  await Promise.allSettled(documentsOf(session).map((doc) => withTimeout(request(doc), FRAME_TIMEOUTS.other)));
}

/** "Undo fill": every frame puts back what the run changed; the marks and the bar go. */
export async function undoFill(tabId: number): Promise<AutofillView> {
  const session = await requireSession(tabId);
  const runId = session.view.runId;
  await eachFrame(session, (doc) => callAutofill(tabId, doc, 'autofill/undo', { runId }));
  await eachFrame(session, (doc) => callAutofill(tabId, doc, 'autofill/clear', {}));
  session.view.undone = true;
  session.view.counts = { ...NO_COUNTS };
  for (const frame of session.frames) {
    frame.counts = { ...NO_COUNTS };
    frame.attention = 0;
  }
  await writeAutofill(tabId, session);
  await changed(tabId);
  return autofillView(tabId);
}

/** "Next field to review": the next field that needs a look, over all frames in page order. */
export async function nextField(tabId: number): Promise<{ found: boolean }> {
  const session = await requireSession(tabId);
  const total = session.frames.reduce((sum, f) => sum + f.attention, 0);
  if (total === 0 || session.view.undone) {
    await updateBar(tabId, session, { kind: 'noneLeft' });
    return { found: false };
  }
  session.cursor = (session.cursor + 1) % total;
  await writeAutofill(tabId, session);
  let index = session.cursor;
  for (const frame of session.frames) {
    if (index < frame.attention) {
      try {
        return await withTimeout(callAutofill(tabId, frame.documentId, 'autofill/focus', { runId: session.view.runId, index }), FRAME_TIMEOUTS.other);
      } catch {
        return { found: false };
      }
    }
    index -= frame.attention;
  }
  return { found: false };
}

/** Questions that must never reach the library, checked once more here (D-17). */
function learnable(item: LearnItem): boolean {
  return sensitiveCategory({ key: 'q', label: item.question, type: item.field_type, required: false }) === null;
}

/** "Save answers" (D-16): the owner's answers as the fields hold them now go to the answer library. */
export async function saveAnswers(tabId: number): Promise<AutofillView> {
  const session = await requireSession(tabId);
  if (session.view.undone) throw new ExtensionError('no_fill');
  const backend = await requireBackend();
  const runId = session.view.runId;
  const collected = await Promise.allSettled(
    session.frames.map((f) => withTimeout(callAutofill(tabId, f.documentId, 'autofill/collect', { runId }), FRAME_TIMEOUTS.other)),
  );
  const items = collected
    .flatMap((r) => (r.status === 'fulfilled' && Array.isArray(r.value.items) ? r.value.items : []))
    .filter(learnable)
    .slice(0, FORM_LIMITS.learnItems);
  if (items.length === 0) {
    await updateBar(tabId, session, { kind: 'nothingToSave' });
    session.view.learned = { created: 0, updated: 0, unchanged: 0, dropped_sensitive: 0, dropped_profile: 0, dropped_empty: 0 };
    await writeAutofill(tabId, session);
    await changed(tabId);
    return autofillView(tabId);
  }
  const body: Schemas['LearnAnswers'] = { page_url: session.pageUrl, items };
  if (session.view.listing !== null) body.listing_id = session.view.listing.id;
  if (session.language !== '') body.language = session.language;
  let learned: Schemas['AnswersLearned'];
  try {
    learned = await send(() => backend.client.POST('/api/v1/autofill/answers/learn', { body, signal: AbortSignal.timeout(TIMEOUTS.write) }));
  } catch (error) {
    await updateBar(tabId, session, { kind: 'saveFailed' });
    throw error;
  }
  session.view.learned = learned;
  await writeAutofill(tabId, session);
  const dropped = learned.dropped_sensitive + learned.dropped_profile + learned.dropped_empty;
  await updateBar(tabId, session, { kind: 'saved', created: learned.created, updated: learned.updated, unchanged: learned.unchanged, dropped });
  await changed(tabId);
  return autofillView(tabId);
}

/** A frame's marks changed (the owner filled a missing field, rewrote a draft). */
export async function frameUpdated(tabId: number, documentId: string | undefined, runId: string, counts: FillCounts, attention: number): Promise<{ accepted: boolean }> {
  const session = await readAutofill(tabId);
  const frame = session?.frames.find((f) => f.documentId === documentId);
  if (session === undefined || frame === undefined || session.view.runId !== runId || session.view.undone) return { accepted: false };
  frame.counts = counts;
  frame.attention = attention;
  session.view.counts = totals(session.frames);
  await writeAutofill(tabId, session);
  await updateBar(tabId, session, null);
  await changed(tabId);
  return { accepted: true };
}

/** A button of the bar on the page. */
export async function barAction(tabId: number, runId: string, action: BarAction): Promise<{ done: boolean }> {
  const session = await readAutofill(tabId);
  if (session?.view.runId !== runId) return { done: false };
  switch (action) {
    case 'next':
      return { done: (await nextField(tabId)).found };
    case 'undo':
      await undoFill(tabId);
      return { done: true };
    case 'save':
      try {
        await saveAnswers(tabId);
        return { done: true };
      } catch {
        return { done: false };
      }
    case 'close':
      await eachFrame(session, (doc) => callAutofill(tabId, doc, 'autofill/clear', {}));
      session.barClosed = true;
      await writeAutofill(tabId, session);
      await changed(tabId);
      return { done: true };
  }
}
