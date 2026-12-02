// The autofill flow's shapes (A-03, D-15 to D-17), shared by the service worker, the autofill
// script it injects into the frames of a tab, and the side panel. The form fields travel in the
// contract's `FormField` shape; the plan's fills reach the frames as `FieldFill`, already reduced
// to what the page needs (no API details, no other frame's fields).
import type { components } from './api/schema.gen';
import type { ColorSchemeSetting } from './messages';

type Schemas = components['schemas'];
export type FormField = Schemas['FormField'];
export type FormFieldType = Schemas['FormFieldType'];
export type FormFieldOption = Schemas['FormFieldOption'];
export type Fill = Schemas['Fill'];
export type FillPlan = Schemas['FillPlan'];
export type FillAction = Schemas['FillAction'];
export type FillSource = Schemas['FillSource'];
export type FillFileRef = Schemas['FillFile'];
export type LearnItem = Schemas['LearnAnswerItem'];
export type AnswersLearned = Schemas['AnswersLearned'];

/** The contract's limits of one scan (CreateFillPlan / FormField). */
export const FORM_LIMITS = {
  fields: 300,
  options: 1000,
  key: 200,
  label: 1000,
  attr: 500,
  ariaLabel: 1000,
  helpText: 2000,
  sectionHeading: 500,
  optionText: 500,
  currentValue: 10_000,
  autocomplete: 100,
  accept: 200,
  pageTitle: 1000,
  url: 2048,
  learnItems: 100,
  question: 1000,
  answer: 10_000,
} as const;

/**
 * Below this confidence a value is shown as "check this" (amber), like the plan's own
 * `needs_review`. AI drafts are capped at 0.7 by the backend and always need review.
 */
export const REVIEW_CONFIDENCE = 0.7;

/**
 * What a field shows after a fill. `filled`: a value from the profile, the CV, the listing or the
 * library (green); `review`: filled, to check (amber: AI drafts, low confidence, a replaced
 * value); `sensitive`: left for the owner (D-17, grey dashed); `missing`: required and still
 * empty (red); `empty`: optional and left empty; `kept`: it held a value and was left alone;
 * `done`: a missing field the owner filled since.
 */
export type FieldState = 'filled' | 'review' | 'sensitive' | 'missing' | 'empty' | 'kept' | 'done';

export interface FillCounts {
  filled: number;
  review: number;
  sensitive: number;
  missing: number;
}

export const NO_COUNTS: FillCounts = { filled: 0, review: 0, sensitive: 0, missing: 0 };

export function addCounts(a: FillCounts, b: FillCounts): FillCounts {
  return { filled: a.filled + b.filled, review: a.review + b.review, sensitive: a.sensitive + b.sensitive, missing: a.missing + b.missing };
}

/** One fill of the plan as a frame applies it. */
export interface FieldFill {
  /** The frame's own key of the field (the worker strips its frame prefix). */
  key: string;
  action: FillAction;
  /** `set`: the text; `select`: the option's label (a fallback when its value is gone). */
  value?: string;
  optionValue?: string;
  optionValues?: string[];
  checked?: boolean;
  source: FillSource;
  /** Shown amber: the plan's needs_review, an AI draft or a low confidence. */
  review: boolean;
  /** The plan says the question is sensitive (D-17): never filled, shown grey. */
  sensitive: boolean;
  reason?: string;
  /** `attach_file`: which of the request's files goes in. */
  fileKind?: string;
}

/** A file the worker fetched with the token and hands to a frame (base64, never a URL). */
export interface FilePayload {
  kind: string;
  name: string;
  type: string;
  base64: string;
}

/** What one frame's scan found. */
export interface FrameScan {
  url: string;
  title: string;
  /** The frame's language (BCP 47) or ''. */
  lang: string;
  /** document.referrer when it is an http(s) address, else ''. */
  referrer: string;
  fields: FormField[];
  /** Fields that held a value and were left out (overwrite off). */
  kept: number;
  /** Fields over the per-scan limit, left out. */
  truncated: number;
  /** Origins of the frame's child frames (to tell which ones the extension cannot reach). */
  childFrames: string[];
}

/** What one frame did with its fills. */
export interface FrameApplied {
  counts: FillCounts;
  /** Fields that need a look (review, missing, sensitive), in page order. */
  attention: number;
}

/** The marks bar's state, sent to the frame that shows it. */
export interface BarState {
  runId: string;
  counts: FillCounts;
  language: 'en' | 'hu';
  /** The owner's colour scheme setting: `system` follows the page's prefers-color-scheme. */
  colorScheme: ColorSchemeSetting;
  /** A line under the counts: what the last action did. */
  note: BarNote | null;
}

export type BarNote =
  | { kind: 'saved'; created: number; updated: number; unchanged: number; dropped: number }
  | { kind: 'nothingToSave' }
  | { kind: 'saveFailed' }
  | { kind: 'noneLeft' };

export type BarAction = 'next' | 'undo' | 'save' | 'close';
export const BAR_ACTIONS: readonly BarAction[] = ['next', 'undo', 'save', 'close'];

/** The last fill of a tab, as the side panel shows it. */
export interface AutofillRunView {
  runId: string;
  counts: FillCounts;
  /** Fields that held a value and were left alone. */
  kept: number;
  /** Fields over the 300-field limit, not read. */
  truncated: number;
  /** Fields found in all frames. */
  fields: number;
  aiStatus: FillPlan['ai_status'];
  /** The file attached, when one was. */
  fileName: string | null;
  /** Why a planned file could not be attached (a catalogue status name or an error code). */
  fileError: string | null;
  /** Origins of frames the extension may not read yet (ask the owner for access). */
  unreachable: string[];
  undone: boolean;
  learned: AnswersLearned | null;
  /** The listing the plan was made for. */
  listing: AutofillListing | null;
}

/** The listing a fill is for: the tab's saved listing, or the one the panel showed before the apply page. */
export interface AutofillListing {
  id: string;
  title: string;
  company: string;
}

export interface AutofillView {
  paired: boolean;
  backendUrl: string;
  /** The listing the next fill would use, as far as the worker knows without asking. */
  listing: AutofillListing | null;
  run: AutofillRunView | null;
  /**
   * "Fill application" could not read the page at all: the origins (`https://host/*`) the owner
   * may grant, the page's first. Empty otherwise.
   */
  blocked: string[];
}

/** The origin pattern chrome.permissions takes for a page address, or null for non-web pages. */
export function originPattern(url: string): string | null {
  try {
    const parsed = new URL(url);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return null;
    return `${parsed.origin}/*`;
  } catch {
    return null;
  }
}

/** The address sent to the backend: origin and path, without the query and fragment (which may hold tokens). */
export function pageAddress(url: string): string | null {
  try {
    const parsed = new URL(url);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return null;
    const address = `${parsed.origin}${parsed.pathname}`;
    return address.length <= FORM_LIMITS.url ? address : null;
  } catch {
    return null;
  }
}
