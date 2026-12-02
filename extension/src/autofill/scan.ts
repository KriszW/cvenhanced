// Scanning a frame for the application form's fields: every visible control in page order
// (shadow roots included), grouped into questions (a radio group is one field, several boxes of
// one question one `checkbox_group`), each described in the contract's `FormField` shape. Only
// these descriptors leave the frame; a field's current value only with "overwrite filled fields",
// where the plan needs it to tell an equal value from one it would replace.
import { FORM_LIMITS, type FormField, type FormFieldOption, type FormFieldType } from '../shared/autofill';
import { ancestors, byId, closestAcross, isTiny, isVisible, isVisibleControl, parentAcross, readableText, walk } from './dom';
import { optionLabel, resolveLabel } from './labels';
import { isSensitive } from './sensitive';
import { oneLine } from './text';

export type FieldKind =
  /** input (text-like), textarea */
  | 'text'
  | 'select'
  /** native radio buttons sharing a name */
  | 'radios'
  /** one checkbox */
  | 'checkbox'
  /** several checkboxes of one question */
  | 'checkboxes'
  | 'file'
  /** an editable combobox (input with a list of suggestions) */
  | 'combobox'
  /** a select-only custom dropdown: a button or element that opens a listbox */
  | 'listbox'
  /** role="radiogroup" with role="radio" elements */
  | 'ariaRadios';

export interface ScannedOption extends FormFieldOption {
  /** The radio or checkbox input, the option element, or the role="option"/"radio" element. */
  element: Element | null;
}

export interface FieldRecord {
  key: string;
  kind: FieldKind;
  /** The control (the first box of a group). */
  element: Element;
  /** Every box of a group, else the control. */
  members: Element[];
  /** What the marks outline: the control, a group's container, a hidden input's stand-in. */
  markTarget: Element;
  options: ScannedOption[];
  field: FormField;
  /** The field held a value when it was scanned. */
  filled: boolean;
  /** This script's own sensitive check (defence in depth, D-17). */
  sensitive: boolean;
}

export interface ScanResult {
  /** Fields to plan. */
  records: FieldRecord[];
  /** Fields that held a value and were left out (overwrite off). */
  kept: FieldRecord[];
  truncated: number;
  childFrames: string[];
}

const SKIPPED_INPUT_TYPES = new Set(['hidden', 'submit', 'button', 'reset', 'image', 'password', 'search', 'range', 'color']);
const TEXT_TYPES: Record<string, FormFieldType> = {
  text: 'text',
  email: 'email',
  tel: 'tel',
  url: 'url',
  number: 'number',
  date: 'date',
  month: 'month',
};
const PLACEHOLDER_OPTION = /^(?:[-–—_.\s]*|select\b.*|choose\b.*|please (?:select|choose)\b.*|pick\b.*|v[áa]lassz.*|k[ée]rj[üu]k,? v[áa]lassz.*|bitte (?:w[äa]hlen|ausw[äa]hlen).*|ausw[äa]hlen.*|w[äa]hlen sie.*|-+\s*\S.*\S\s*-+)$/i;

/** Whether a choice is a "Select…" placeholder rather than an answer. */
export function isPlaceholderOption(value: string, label: string): boolean {
  return value === '' || PLACEHOLDER_OPTION.test(label.trim());
}

const textCut = (value: string | null | undefined, max: number): string => oneLine(value, max);

/** Unique values for the plan: a duplicate (or a missing value attribute) gets the label or a position. */
function uniqueOptions(options: ScannedOption[]): ScannedOption[] {
  const seen = new Set<string>();
  return options.slice(0, FORM_LIMITS.options).map((o, i) => {
    let value = o.value.slice(0, FORM_LIMITS.optionText);
    if (seen.has(value)) value = `${o.label.slice(0, 480)}#${String(i)}`;
    seen.add(value);
    return { ...o, value, label: o.label.slice(0, FORM_LIMITS.optionText) };
  });
}

function selectOptions(select: HTMLSelectElement): ScannedOption[] {
  return uniqueOptions([...select.options].map((o) => ({ value: o.value, label: oneLine(o.label || o.text, FORM_LIMITS.optionText), element: o })));
}

function boxOptions(boxes: HTMLInputElement[]): ScannedOption[] {
  return uniqueOptions(
    boxes.map((box) => {
      const label = optionLabel(box);
      const attr = box.getAttribute('value');
      return { value: attr === null || attr === 'on' ? label : attr, label, element: box };
    }),
  );
}

/** The listbox a combobox or a dropdown button controls, when it is in the DOM now. */
export function listboxOf(el: Element): Element | null {
  for (const attr of ['aria-controls', 'aria-owns']) {
    for (const id of (el.getAttribute(attr) ?? '').split(/\s+/)) {
      const target = id === '' ? null : byId(el, id);
      if (target === null) continue;
      if (target.getAttribute('role') === 'listbox') return target;
      const inner = target.querySelector('[role="listbox"]');
      if (inner !== null) return inner;
    }
  }
  return null;
}

export function listboxOptions(listbox: Element): ScannedOption[] {
  const out: ScannedOption[] = [];
  for (const option of listbox.querySelectorAll('[role="option"]')) {
    if (out.length >= FORM_LIMITS.options) break;
    const label = oneLine(readableText(option) || option.getAttribute('aria-label'), FORM_LIMITS.optionText);
    if (label === '') continue;
    out.push({ value: option.getAttribute('data-value') ?? label, label, element: option });
  }
  return uniqueOptions(out);
}

function comboboxOptions(input: Element): ScannedOption[] {
  if (input instanceof HTMLInputElement && input.list !== null) {
    return uniqueOptions([...input.list.querySelectorAll('option')].map((o) => ({ value: o.value, label: oneLine(o.label || o.value, FORM_LIMITS.optionText), element: o })));
  }
  const listbox = listboxOf(input);
  return listbox === null ? [] : listboxOptions(listbox);
}

function ariaRadioOptions(group: Element): ScannedOption[] {
  return uniqueOptions(
    [...group.querySelectorAll('[role="radio"]')].map((radio) => {
      const label = oneLine(readableText(radio) || radio.getAttribute('aria-label'), FORM_LIMITS.optionText);
      return { value: radio.getAttribute('data-value') ?? label, label, element: radio };
    }),
  );
}

/** The smallest element holding every member (crossing into shadow hosts when it must). */
function commonContainer(members: Element[]): Element {
  const [first] = members;
  if (first === undefined) throw new Error('empty group');
  for (const node of ancestors(first)) {
    if (members.every((m) => node.contains(m))) return node;
  }
  return parentAcross(first) ?? first;
}

function isEditableCombobox(el: Element): boolean {
  if (!(el instanceof HTMLInputElement)) return false;
  if (el.getAttribute('role') === 'combobox' || el.list !== null) return true;
  const auto = el.getAttribute('aria-autocomplete');
  if (auto === 'list' || auto === 'both') return true;
  return closestAcross(el, '[role="combobox"]') !== null;
}

/** A dropdown that is not a native select: a button opening a listbox, or role="combobox" without a text box. */
function isListboxControl(el: Element): boolean {
  if (el instanceof HTMLButtonElement) return el.getAttribute('aria-haspopup') === 'listbox' && el.type === 'button';
  return el.getAttribute('role') === 'combobox' && !(el instanceof HTMLInputElement) && el.querySelector('input, textarea') === null;
}

function isDisabled(el: Element): boolean {
  if (el instanceof HTMLInputElement || el instanceof HTMLSelectElement || el instanceof HTMLTextAreaElement || el instanceof HTMLButtonElement) {
    if (el.disabled) return true;
  }
  if (el.getAttribute('aria-disabled') === 'true') return true;
  return (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) && el.readOnly && el.type !== 'file';
}

/** A field a person cannot see or reach: a honeypot or a hidden stand-in of a custom control. */
function isDecoy(el: Element): boolean {
  if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement)) return false;
  if (el instanceof HTMLInputElement && (el.type === 'file' || el.type === 'radio' || el.type === 'checkbox')) return false;
  return el.getAttribute('aria-hidden') === 'true' || (el.tabIndex < 0 && el.getAttribute('tabindex') !== null && !isVisible(el));
}

function attr(el: Element, name: string, max: number): string | undefined {
  const value = el.getAttribute(name);
  if (value === null) return undefined;
  const cut = value.trim().slice(0, max);
  return cut === '' ? undefined : cut;
}

/** A name for a control without name and id: Workday-style automation ids say what it is. */
function nameOf(el: Element): string | undefined {
  return attr(el, 'name', FORM_LIMITS.attr) ?? attr(el, 'data-automation-id', FORM_LIMITS.attr);
}

/** The label of a "listbox" dropdown shows its value; a placeholder text means nothing is chosen. */
function dropdownText(el: Element): string {
  return oneLine(readableText(el), FORM_LIMITS.optionText);
}

interface Candidate {
  kind: FieldKind;
  element: Element;
  members: Element[];
  heading: string;
}

/** Whether a field holds something the owner (or the page) put there. */
export function currentState(kind: FieldKind, element: Element, options: ScannedOption[]): { filled: boolean; value: string } {
  switch (kind) {
    case 'text':
    case 'combobox': {
      const value = element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement ? element.value : '';
      const placeholder = element.getAttribute('placeholder') ?? '';
      return { filled: value.trim() !== '' && value.trim() !== placeholder.trim(), value };
    }
    case 'select': {
      const select = element as HTMLSelectElement;
      if (select.multiple) {
        const values = [...select.selectedOptions].map((o) => o.value);
        return { filled: values.length > 0, value: values.join('\n') };
      }
      const selected = select.selectedIndex >= 0 ? select.options[select.selectedIndex] : undefined;
      if (selected === undefined || isPlaceholderOption(selected.value, selected.label || selected.text) || (selected.disabled && select.selectedIndex === 0)) {
        return { filled: false, value: selected?.value ?? '' };
      }
      // A select without a chosen option shows its first one: the browser's pick, not an answer.
      const explicit = [...select.options].some((o) => o.defaultSelected);
      return { filled: explicit || select.selectedIndex !== 0, value: selected.value };
    }
    case 'radios':
    case 'checkboxes': {
      const checked = options.filter((o) => o.element instanceof HTMLInputElement && o.element.checked).map((o) => o.value);
      return { filled: checked.length > 0, value: checked.join('\n') };
    }
    case 'checkbox': {
      const box = element as HTMLInputElement;
      return { filled: box.checked, value: box.checked ? 'true' : 'false' };
    }
    case 'file': {
      const count = (element as HTMLInputElement).files?.length ?? 0;
      return { filled: count > 0, value: count > 0 ? 'file' : '' };
    }
    case 'listbox': {
      const text = dropdownText(element);
      const known = options.find((o) => o.label === text);
      return { filled: text !== '' && !isPlaceholderOption('x', text) && (known === undefined || !isPlaceholderOption(known.value, known.label)), value: known?.value ?? text };
    }
    case 'ariaRadios': {
      const checked = options.filter((o) => o.element?.getAttribute('aria-checked') === 'true').map((o) => o.value);
      return { filled: checked.length > 0, value: checked.join('\n') };
    }
  }
}

function typeOf(kind: FieldKind, element: Element): FormFieldType {
  switch (kind) {
    case 'text':
      if (element instanceof HTMLTextAreaElement) return 'textarea';
      return TEXT_TYPES[(element as HTMLInputElement).type] ?? 'other';
    case 'select':
      return (element as HTMLSelectElement).multiple ? 'checkbox_group' : 'select';
    case 'radios':
    case 'ariaRadios':
      return 'radio';
    case 'checkbox':
      return 'checkbox';
    case 'checkboxes':
      return 'checkbox_group';
    case 'file':
      return 'file';
    case 'combobox':
    case 'listbox':
      return 'combobox';
  }
  return 'other';
}

function optionsOf(kind: FieldKind, element: Element, members: Element[]): ScannedOption[] {
  switch (kind) {
    case 'select':
      return selectOptions(element as HTMLSelectElement);
    case 'radios':
    case 'checkboxes':
      return boxOptions(members as HTMLInputElement[]);
    case 'combobox':
    case 'listbox':
      return comboboxOptions(element);
    case 'ariaRadios':
      return ariaRadioOptions(element);
    default:
      return [];
  }
}

function markTargetOf(kind: FieldKind, element: Element, members: Element[]): Element {
  if (kind === 'radios' || kind === 'checkboxes') return members.length > 1 ? commonContainer(members) : element;
  if ((kind === 'file' || kind === 'checkbox') && (!isVisible(element) || isTiny(element))) {
    const label = [...((element as HTMLInputElement).labels ?? [])].find((l) => isVisible(l) && !isTiny(l));
    if (label !== undefined) return label;
    return parentAcross(element) ?? element;
  }
  return element;
}

function isRequired(kind: FieldKind, element: Element, members: Element[], starred: boolean): boolean {
  if (starred) return true;
  const own = (el: Element): boolean =>
    el.getAttribute('aria-required') === 'true' ||
    ((el instanceof HTMLInputElement || el instanceof HTMLSelectElement || el instanceof HTMLTextAreaElement) && el.required);
  if (members.some(own)) return true;
  if (kind === 'radios' || kind === 'checkboxes' || kind === 'ariaRadios') {
    const group = closestAcross(element, '[role="radiogroup"], [role="group"], fieldset');
    return group?.getAttribute('aria-required') === 'true';
  }
  return false;
}

function describe(candidate: Candidate, key: string, overwrite: boolean): FieldRecord {
  const { kind, element, members } = candidate;
  const group = kind === 'radios' || kind === 'checkboxes' ? (members.length > 1 ? commonContainer(members) : null) : kind === 'ariaRadios' ? element : null;
  const info = resolveLabel(kind === 'ariaRadios' ? (element.querySelector('[role="radio"]') ?? element) : element, group);
  const options = optionsOf(kind, element, members);
  const state = currentState(kind, element, options);
  const field: FormField = { key, label: info.label, type: typeOf(kind, element), required: isRequired(kind, element, members, info.starred) };
  const name = nameOf(element);
  if (name !== undefined) field.name = name;
  const id = attr(element, 'id', FORM_LIMITS.attr);
  if (id !== undefined) field.id_attr = id;
  if (info.placeholder !== '') field.placeholder = info.placeholder;
  if (info.ariaLabel !== '') field.aria_label = info.ariaLabel;
  if (info.helpText !== '') field.help_text = info.helpText;
  const heading = textCut(candidate.heading, FORM_LIMITS.sectionHeading);
  if (heading !== '' && heading !== info.label) field.section_heading = heading;
  if (options.length > 0) field.options = options.map(({ value, label }) => ({ value, label }));
  if ((element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement) && element.maxLength > 0 && kind === 'text') {
    field.max_length = Math.min(element.maxLength, 1_000_000);
  }
  const autocomplete = attr(element, 'autocomplete', FORM_LIMITS.autocomplete);
  if (autocomplete !== undefined && !/^(on|off)$/i.test(autocomplete)) field.autocomplete_attr = autocomplete;
  if (kind === 'file') {
    const accept = attr(element, 'accept', FORM_LIMITS.accept);
    if (accept !== undefined) field.accept = accept;
  }
  if (overwrite && state.filled) field.current_value = state.value.slice(0, FORM_LIMITS.currentValue);
  return {
    key,
    kind,
    element,
    members,
    markTarget: markTargetOf(kind, element, members),
    options,
    field,
    filled: state.filled,
    sensitive: isSensitive(field),
  };
}

function isHeading(el: Element): boolean {
  return /^H[1-6]$/.test(el.tagName) || el.tagName === 'LEGEND' || el.getAttribute('role') === 'heading';
}

/** The groups of native boxes, by root, form and name (a box without a name is its own group). */
function groupKey(input: HTMLInputElement, index: number): string {
  const root = input.getRootNode();
  const rootKey = root instanceof ShadowRoot ? `s${String(rootIds.get(root) ?? registerRoot(root))}` : 'd';
  const formKey = input.form === null ? '' : `f${String(formIds.get(input.form) ?? registerForm(input.form))}`;
  return input.name === '' ? `${input.type}|${String(index)}` : `${input.type}|${rootKey}|${formKey}|${input.name}`;
}
const rootIds = new WeakMap<ShadowRoot, number>();
const formIds = new WeakMap<HTMLFormElement, number>();
let nextId = 0;
function registerRoot(root: ShadowRoot): number {
  rootIds.set(root, ++nextId);
  return nextId;
}
function registerForm(form: HTMLFormElement): number {
  formIds.set(form, ++nextId);
  return nextId;
}

/** Checkboxes without a shared name in one fieldset (or group) with a question: one group. */
function regroupFieldsetBoxes(candidates: Candidate[]): Candidate[] {
  const out: Candidate[] = [];
  const byGroup = new Map<Element, Candidate>();
  for (const c of candidates) {
    if (c.kind !== 'checkbox') {
      out.push(c);
      continue;
    }
    const group = closestAcross(c.element, 'fieldset, [role="group"]');
    const hasQuestion = group !== null && (group.tagName === 'FIELDSET' ? group.querySelector(':scope > legend') !== null : group.hasAttribute('aria-label') || group.hasAttribute('aria-labelledby'));
    const onlyBoxes = group !== null && [...group.querySelectorAll('input, select, textarea')].every((el) => el instanceof HTMLInputElement && el.type === 'checkbox');
    if (group === null || !hasQuestion || !onlyBoxes || group.querySelectorAll('input[type="checkbox"]').length < 2) {
      out.push(c);
      continue;
    }
    const existing = byGroup.get(group);
    if (existing === undefined) {
      const merged: Candidate = { kind: 'checkboxes', element: c.element, members: [c.element], heading: c.heading };
      byGroup.set(group, merged);
      out.push(merged);
    } else {
      existing.members.push(c.element);
    }
  }
  return out.map((c) => (c.kind === 'checkboxes' && c.members.length === 1 ? { ...c, kind: 'checkbox' } : c));
}

/** The visible controls of the frame, in page order, grouped into questions. */
function candidatesOf(root: Document, skip: Element | null): { candidates: Candidate[]; frames: string[] } {
  const candidates: Candidate[] = [];
  const groups = new Map<string, Candidate>();
  const frames: string[] = [];
  let heading = '';
  let index = 0;
  walk(root, (el) => {
    if (skip !== null && el === skip) return 'skip';
    if (isHeading(el)) {
      const text = oneLine(readableText(el, 600), FORM_LIMITS.sectionHeading);
      if (text !== '') heading = text;
      return undefined;
    }
    if (el.tagName === 'IFRAME' || el.tagName === 'FRAME') {
      try {
        const src = (el as HTMLIFrameElement).src;
        const url = new URL(src, root.location.href);
        if ((url.protocol === 'http:' || url.protocol === 'https:') && isVisible(el)) frames.push(url.origin);
      } catch {
        // Not an address.
      }
      return 'skip';
    }
    let candidate: Candidate | null = null;
    if (el instanceof HTMLInputElement) {
      const type = el.type;
      if (SKIPPED_INPUT_TYPES.has(type)) return undefined;
      if (type === 'radio' || type === 'checkbox') {
        const key = groupKey(el, index++);
        const existing = groups.get(key);
        if (existing !== undefined) {
          existing.members.push(el);
          if (existing.kind === 'checkbox') existing.kind = 'checkboxes';
          return undefined;
        }
        candidate = { kind: type === 'radio' ? 'radios' : 'checkbox', element: el, members: [el], heading };
        groups.set(key, candidate);
      } else if (type === 'file') {
        candidate = { kind: 'file', element: el, members: [el], heading };
      } else if (isEditableCombobox(el)) {
        candidate = { kind: 'combobox', element: el, members: [el], heading };
      } else if (TEXT_TYPES[type] !== undefined) {
        candidate = { kind: 'text', element: el, members: [el], heading };
      } else {
        return undefined;
      }
    } else if (el instanceof HTMLTextAreaElement) {
      candidate = { kind: 'text', element: el, members: [el], heading };
    } else if (el instanceof HTMLSelectElement) {
      candidate = { kind: 'select', element: el, members: [el], heading };
    } else if (isListboxControl(el)) {
      candidate = { kind: 'listbox', element: el, members: [el], heading };
    } else if (el.getAttribute('role') === 'radiogroup' && el.querySelector('[role="radio"]') !== null && el.querySelector('input[type="radio"]') === null) {
      candidate = { kind: 'ariaRadios', element: el, members: [el], heading };
    }
    if (candidate !== null) candidates.push(candidate);
    return undefined;
  });
  return { candidates: regroupFieldsetBoxes(candidates), frames };
}

function usable(c: Candidate): boolean {
  const boxes = c.kind === 'radios' || c.kind === 'checkboxes' || c.kind === 'checkbox' || c.kind === 'file';
  const visible = c.members.some((m) => (boxes ? isVisibleControl(m) : isVisible(m)));
  return visible && !c.members.every(isDisabled) && !isDecoy(c.element);
}

/**
 * Reads the frame's form. With `overwrite` off, fields that hold a value are left out (they are
 * kept as they are); with it on, they are planned with their current value.
 */
export function scanDocument(doc: Document, overwrite: boolean, skip: Element | null = null): ScanResult {
  const { candidates, frames } = candidatesOf(doc, skip);
  const records: FieldRecord[] = [];
  const kept: FieldRecord[] = [];
  let truncated = 0;
  for (const candidate of candidates) {
    if (!usable(candidate)) continue;
    if (records.length >= FORM_LIMITS.fields) {
      truncated++;
      continue;
    }
    const record = describe(candidate, `k${String(records.length + kept.length)}`, overwrite);
    if (!overwrite && record.filled) kept.push(record);
    else records.push(record);
  }
  return { records, kept, truncated, childFrames: [...new Set(frames)] };
}
