// One fill of one frame: applies the plan's fills to the scanned fields, remembers what each held
// before (for "Undo fill"), marks them, follows the owner's edits of marked fields (a missing
// field filled in, a draft rewritten), finds the next field that needs a look, and collects the
// owner's answers for "Save answers" (D-16; never a sensitive question's, D-17).
import { FORM_LIMITS, NO_COUNTS, type FieldFill, type FieldState, type FilePayload, type FillCounts, type FormFieldType, type LearnItem } from '../shared/autofill';
import {
  fileFrom,
  fillAriaRadios,
  fillCheckbox,
  fillCheckboxes,
  fillCombobox,
  fillFile,
  fillListbox,
  fillRadios,
  fillSelect,
  fillText,
  notifyChange,
  setChecked,
  setValue,
  type FillOutcome,
} from './fill';
import { flash, mark, unmark } from './marks';
import { currentState, type FieldRecord } from './scan';
import { oneLine } from './text';

type Snapshot =
  | { kind: 'value'; value: string }
  | { kind: 'selected'; selected: boolean[] }
  | { kind: 'checked'; checked: boolean[] }
  | { kind: 'files'; files: File[] }
  | { kind: 'ariaChecked'; checked: Element | null }
  | { kind: 'none' };

interface Entry {
  record: FieldRecord;
  fill: FieldFill | null;
  state: FieldState;
  /** What the fill put in (to tell the owner's later edits). */
  filledValue: string | null;
  snapshot: Snapshot | null;
}

/** Field types whose answers "Save answers" keeps (contact data, dates and files stay with the profile). */
const LEARNABLE_TYPES = new Set<FormFieldType>(['text', 'textarea', 'select', 'radio', 'checkbox_group', 'combobox', 'number']);
const TYPED_TYPES = new Set<FormFieldType>(['text', 'textarea', 'number']);
const SOURCE_OF_TRUTH = new Set(['profile', 'cv', 'tailored_cv', 'listing']);

function snapshotOf(record: FieldRecord): Snapshot {
  const el = record.element;
  switch (record.kind) {
    case 'text':
    case 'combobox':
      return { kind: 'value', value: (el as HTMLInputElement | HTMLTextAreaElement).value };
    case 'select':
      return { kind: 'selected', selected: [...(el as HTMLSelectElement).options].map((o) => o.selected) };
    case 'radios':
    case 'checkboxes':
    case 'checkbox':
      return { kind: 'checked', checked: record.members.map((m) => (m as HTMLInputElement).checked) };
    case 'file':
      return { kind: 'files', files: [...((el as HTMLInputElement).files ?? [])] };
    case 'ariaRadios':
      return { kind: 'ariaChecked', checked: record.options.find((o) => o.element?.getAttribute('aria-checked') === 'true')?.element ?? null };
    case 'listbox':
      return { kind: 'none' };
  }
}

/** Puts a field back as the snapshot says; false when it cannot be (a custom dropdown). */
function restore(record: FieldRecord, snapshot: Snapshot): boolean {
  const el = record.element;
  switch (snapshot.kind) {
    case 'value':
      setValue(el as HTMLInputElement, snapshot.value);
      notifyChange(el, snapshot.value);
      return true;
    case 'selected': {
      const select = el as HTMLSelectElement;
      [...select.options].forEach((o, i) => {
        o.selected = snapshot.selected[i] ?? false;
      });
      if (!select.multiple) setValue(select, select.options[select.selectedIndex]?.value ?? '');
      notifyChange(select);
      return true;
    }
    case 'checked':
      record.members.forEach((m, i) => {
        const box = m as HTMLInputElement;
        const want = snapshot.checked[i] ?? false;
        if (box.checked === want) return;
        if (box.type === 'checkbox' || want) box.click();
        if (box.checked !== want) {
          setChecked(box, want);
          notifyChange(box);
        }
      });
      return true;
    case 'files': {
      const input = el as HTMLInputElement;
      const transfer = new DataTransfer();
      for (const file of snapshot.files) transfer.items.add(file);
      input.files = transfer.files;
      notifyChange(input);
      return true;
    }
    case 'ariaChecked':
      if (snapshot.checked instanceof HTMLElement) snapshot.checked.click();
      return snapshot.checked !== null;
    case 'none':
      return false;
  }
}

/** The labels of the chosen options of a choice field, else its text. */
function answerText(record: FieldRecord): string {
  const { value } = currentState(record.kind, record.element, record.options);
  if (record.options.length === 0 || record.kind === 'combobox') return value;
  const chosen = value.split('\n');
  return record.options.filter((o) => chosen.includes(o.value)).map((o) => o.label).join('\n');
}

function isEmptyNow(record: FieldRecord): boolean {
  return !currentState(record.kind, record.element, record.options).filled;
}

export class FrameRun {
  readonly runId: string;
  private readonly entries: Entry[];
  private readonly kept: FieldRecord[];
  private listeners: [Element, string, EventListener][] = [];
  private cursor = -1;
  private onChange: (() => void) | null = null;

  constructor(runId: string, records: FieldRecord[], kept: FieldRecord[]) {
    this.runId = runId;
    this.entries = records.map((record) => ({ record, fill: null, state: 'empty', filledValue: null, snapshot: null }));
    this.kept = kept;
  }

  /**
   * Fills the fields of the plan, in page order, and marks them. A sensitive field (the plan's
   * word or this script's own check) is never touched. With `overwrite` off, a field that holds a
   * value by now is left alone.
   */
  async apply(fills: FieldFill[], files: FilePayload[], overwrite: boolean): Promise<void> {
    const byKey = new Map(fills.map((f) => [f.key, f]));
    const fileByKind = new Map<string, File>();
    const fileFor = (kind: string | undefined): File | undefined => {
      const payload = files.find((f) => f.kind === (kind ?? 'cv'));
      if (payload === undefined) return undefined;
      const existing = fileByKind.get(payload.kind);
      if (existing !== undefined) return existing;
      const file = fileFrom(payload);
      fileByKind.set(payload.kind, file);
      return file;
    };
    const release = guardSubmits(this.entries.map((e) => e.record.element));
    try {
      for (const entry of this.entries) {
        entry.fill = byKey.get(entry.record.key) ?? null;
        await this.applyOne(entry, overwrite, fileFor);
      }
    } finally {
      release();
    }
    for (const entry of this.entries) mark(entry.record.markTarget, entry.state);
    this.follow();
  }

  private async applyOne(entry: Entry, overwrite: boolean, fileFor: (kind: string | undefined) => File | undefined): Promise<void> {
    const { record, fill } = entry;
    if (record.sensitive || fill?.sensitive === true) {
      entry.state = 'sensitive';
      return;
    }
    if (fill === null || fill.action === 'skip') {
      entry.state = record.field.required && isEmptyNow(record) ? 'missing' : 'empty';
      return;
    }
    if (!overwrite && !isEmptyNow(record)) {
      entry.state = 'kept';
      return;
    }
    const snapshot = snapshotOf(record);
    const before = currentState(record.kind, record.element, record.options).value;
    let outcome: FillOutcome;
    try {
      outcome = await this.put(record, fill, fileFor);
    } catch {
      outcome = 'failed';
    }
    if (outcome === 'filled') {
      entry.snapshot = snapshot;
      entry.state = fill.review ? 'review' : 'filled';
      entry.filledValue = currentState(record.kind, record.element, record.options).value;
      return;
    }
    // Could not be filled ("needs you"): what a half-done attempt changed goes back.
    if (currentState(record.kind, record.element, record.options).value !== before) restore(record, snapshot);
    entry.state = record.field.required ? 'missing' : 'review';
  }

  private async put(record: FieldRecord, fill: FieldFill, fileFor: (kind: string | undefined) => File | undefined): Promise<FillOutcome> {
    switch (fill.action) {
      case 'set':
        if (record.kind === 'text') return fillText(record.element, fill.value ?? '');
        if (record.kind === 'combobox') return fillCombobox(record, fill);
        if (record.kind === 'listbox') return fillListbox(record, fill);
        if (record.kind === 'select') return fillSelect(record, { ...fill, optionValue: undefined });
        return 'failed';
      case 'select':
        switch (record.kind) {
          case 'select':
            return fillSelect(record, fill);
          case 'radios':
            return fillRadios(record, fill);
          case 'ariaRadios':
            return fillAriaRadios(record, fill);
          case 'combobox':
            return fillCombobox(record, fill);
          case 'listbox':
            return fillListbox(record, fill);
          case 'text':
            return fillText(record.element, fill.value ?? '');
          default:
            return 'failed';
        }
      case 'check':
        if (record.kind === 'checkbox') return fillCheckbox(record, fill);
        if (record.kind === 'checkboxes') return fillCheckboxes(record, fill);
        if (record.kind === 'select') return fillSelect(record, fill);
        return 'failed';
      case 'attach_file': {
        const file = fileFor(fill.fileKind);
        return record.kind === 'file' && file !== undefined ? fillFile(record.element, file) : 'failed';
      }
      case 'skip':
        return 'failed';
    }
  }

  /** Follows the owner's edits of the marked fields. */
  private follow(): void {
    for (const entry of this.entries) {
      if (entry.state === 'empty' || entry.state === 'kept') continue;
      for (const member of entry.record.members) {
        const listener = (): void => {
          this.recheck(entry);
        };
        for (const type of ['input', 'change']) {
          member.addEventListener(type, listener);
          this.listeners.push([member, type, listener]);
        }
      }
    }
  }

  private unfollow(): void {
    for (const [el, type, listener] of this.listeners) el.removeEventListener(type, listener);
    this.listeners = [];
  }

  private recheck(entry: Entry): void {
    const { record } = entry;
    const now = currentState(record.kind, record.element, record.options);
    const before = entry.state;
    if (entry.state === 'missing' && now.filled) entry.state = 'done';
    else if (entry.state === 'done' && !now.filled && record.field.required) entry.state = 'missing';
    else if (entry.state === 'review' && now.filled && now.value !== entry.filledValue) entry.state = 'filled';
    else if ((entry.state === 'filled' || entry.state === 'review') && !now.filled && record.field.required) entry.state = 'missing';
    if (entry.state !== before) {
      mark(record.markTarget, entry.state);
      this.onChange?.();
    }
  }

  /** Called when the owner's edits change the counts. */
  setOnChange(listener: () => void): void {
    this.onChange = listener;
  }

  counts(): FillCounts {
    const counts = { ...NO_COUNTS };
    for (const { state } of this.entries) {
      if (state === 'filled' || state === 'review' || state === 'sensitive' || state === 'missing') counts[state]++;
    }
    return counts;
  }

  private attentionEntries(): Entry[] {
    return this.entries.filter((e) => e.state === 'review' || e.state === 'missing' || e.state === 'sensitive');
  }

  attention(): number {
    return this.attentionEntries().length;
  }

  /** Brings the n-th field that needs a look into view and focuses it. */
  focus(index: number): boolean {
    const entry = this.attentionEntries()[index];
    if (entry === undefined) return false;
    this.cursor = index;
    const { record } = entry;
    const target = record.kind === 'radios' || record.kind === 'checkboxes' ? (record.members[0] ?? record.element) : record.element;
    let reduce = true;
    try {
      reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;
    } catch {
      // No media queries here: no animation.
    }
    try {
      record.markTarget.scrollIntoView({ block: 'center', behavior: reduce ? 'auto' : 'smooth' });
    } catch {
      // Old engines without options.
    }
    if (target instanceof HTMLElement) target.focus({ preventScroll: true });
    flash(record.markTarget);
    return true;
  }

  /** Puts back what this run changed and takes its marks away. */
  undo(): number {
    this.unfollow();
    let restored = 0;
    for (const entry of [...this.entries].reverse()) {
      if (entry.snapshot !== null && restore(entry.record, entry.snapshot)) restored++;
      entry.snapshot = null;
      unmark(entry.record.markTarget);
    }
    return restored;
  }

  /** Takes the marks away and stops following edits; the values stay. */
  clear(): void {
    this.unfollow();
    for (const entry of this.entries) unmark(entry.record.markTarget);
  }

  /**
   * The owner's answers to open questions, as the fields hold them now: AI drafts and library
   * answers (as kept or edited), and what the owner typed into questions the plan left open or
   * answered before the fill. Never a sensitive question's (by the plan's word or this script's
   * check), a consent, contact data, a date or a file; never a value straight from the profile or
   * the CV (the profile stays their one source).
   */
  collect(): LearnItem[] {
    const items: LearnItem[] = [];
    const consider = (record: FieldRecord, fill: FieldFill | null): void => {
      if (items.length >= FORM_LIMITS.learnItems) return;
      if (record.sensitive || fill?.sensitive === true || fill?.reason === 'CONSENT_REQUIRED') return;
      if (!LEARNABLE_TYPES.has(record.field.type)) return;
      if (fill !== null && SOURCE_OF_TRUTH.has(fill.source)) return;
      const { label, aria_label: ariaLabel, placeholder } = record.field;
      const question = oneLine([label, ariaLabel, placeholder].find((text) => text !== undefined && text.trim() !== '') ?? '', FORM_LIMITS.question);
      const answer = answerText(record).trim().slice(0, FORM_LIMITS.answer);
      if (question === '' || answer === '') return;
      items.push({ question, answer, field_type: record.field.type, was_ai_draft: fill?.source === 'ai_draft' });
    };
    for (const entry of this.entries) consider(entry.record, entry.fill);
    // What the owner typed before the fill (a choice the page made itself is no answer of theirs).
    for (const record of this.kept) if (TYPED_TYPES.has(record.field.type)) consider(record, null);
    return items;
  }

  get position(): number {
    return this.cursor;
  }

  /** The fields this fill put a value in (the form whose sending counts as the owner's application, A-09). */
  filledElements(): Element[] {
    return this.entries.filter((e) => e.snapshot !== null).map((e) => e.record.element);
  }
}

/**
 * While the fill runs, a submit of any form in the frame is stopped: nothing the fill does may
 * send the application (D-15), not even a page handler reacting to a change.
 */
function guardSubmits(elements: Element[]): () => void {
  const roots = new Set<Document | ShadowRoot>();
  for (const el of elements) {
    const root = el.getRootNode();
    if (root instanceof Document || root instanceof ShadowRoot) roots.add(root);
  }
  if (elements.length > 0) roots.add(elements[0]?.ownerDocument ?? document);
  const stop = (event: Event): void => {
    event.preventDefault();
    event.stopImmediatePropagation();
  };
  for (const root of roots) root.addEventListener('submit', stop, true);
  return () => {
    // Events the fill caused may still be queued: the guard stays one more turn.
    setTimeout(() => {
      for (const root of roots) root.removeEventListener('submit', stop, true);
    }, 0);
  };
}
