// Putting values into a page's controls so that the page's own code notices, whatever framework
// it uses: values go through the native setter of the element's prototype (React's value tracker
// then sees a change), followed by the events a person's typing would cause (input, change,
// blur). Choices are made the way a person makes them: clicking the radio or checkbox, choosing
// the option of a select, opening a custom dropdown and clicking its option. Nothing here ever
// clicks a submit, next or apply control (D-15); `isSafeToClick` guards every click that is not on
// a radio or checkbox.
import type { FieldFill, FilePayload } from '../shared/autofill';
import { readableText } from './dom';
import { listboxOf, listboxOptions, type FieldRecord, type ScannedOption } from './scan';
import { normalise } from './text';

/** How long a custom dropdown may take to show its options after it was opened or typed into. */
const LISTBOX_WAIT_MS = 1_500;
const POLL_MS = 50;

export type FillOutcome = 'filled' | 'failed';

/** The value setter of the element's own prototype chain (what typing goes through). */
function nativeSetter(el: Element, property: 'value' | 'checked'): ((this: Element, v: unknown) => void) | undefined {
  let proto: unknown = Object.getPrototypeOf(el);
  while (typeof proto === 'object' && proto !== null) {
    const descriptor = Object.getOwnPropertyDescriptor(proto, property);
    // eslint-disable-next-line @typescript-eslint/unbound-method -- called with the element as `this` (setter.call(el, …))
    if (descriptor?.set !== undefined) return descriptor.set;
    proto = Object.getPrototypeOf(proto);
  }
  return undefined;
}

function fire(el: Element, event: Event): void {
  try {
    el.dispatchEvent(event);
  } catch {
    // A page handler threw: the value is set all the same.
  }
}

/** The events of a person changing a field: React, Vue and Angular all listen to some of them. */
export function notifyChange(el: Element, data: string | null = null): void {
  fire(el, new FocusEvent('focus'));
  fire(el, new FocusEvent('focusin', { bubbles: true, composed: true }));
  fire(el, new InputEvent('input', { bubbles: true, composed: true, inputType: 'insertReplacementText', data }));
  fire(el, new Event('change', { bubbles: true }));
  fire(el, new FocusEvent('blur'));
  fire(el, new FocusEvent('focusout', { bubbles: true, composed: true }));
}

export function setValue(el: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement, value: string): void {
  const setter = nativeSetter(el, 'value');
  if (setter === undefined) el.value = value;
  else setter.call(el, value);
}

export function setChecked(el: HTMLInputElement, checked: boolean): void {
  const setter = nativeSetter(el, 'checked');
  if (setter === undefined) el.checked = checked;
  else setter.call(el, checked);
}

/** Types a text into a text box or text area. */
export function fillText(el: Element, value: string): FillOutcome {
  if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) return 'failed';
  setValue(el, value);
  notifyChange(el, value);
  return el.value.trim() !== '' ? 'filled' : 'failed';
}

const sameText = (a: string, b: string): boolean => normalise(a) === normalise(b) && normalise(a) !== '';

/**
 * The option the plan means: by its value, else by its label. `loose` (a list that filters as one
 * types): also an option that starts with the text ("Budapest" → "Budapest, Hungary").
 */
export function findOption(options: ScannedOption[], value: string | undefined, label: string | undefined, loose = false): ScannedOption | undefined {
  const exact =
    (value === undefined ? undefined : options.find((o) => o.value === value)) ??
    (label === undefined ? undefined : options.find((o) => sameText(o.label, label))) ??
    (value === undefined ? undefined : options.find((o) => sameText(o.label, value)));
  if (exact !== undefined || !loose || label === undefined || normalise(label) === '') return exact;
  const wanted = normalise(label);
  return options.find((o) => normalise(o.label).startsWith(`${wanted} `)) ?? options.find((o) => ` ${normalise(o.label)} `.includes(` ${wanted} `));
}

export function fillSelect(record: FieldRecord, fill: FieldFill): FillOutcome {
  const select = record.element;
  if (!(select instanceof HTMLSelectElement)) return 'failed';
  if (select.multiple) {
    const wanted = new Set(fill.optionValues ?? []);
    for (const o of record.options) {
      if (o.element instanceof HTMLOptionElement) o.element.selected = wanted.has(o.value);
    }
    notifyChange(select);
    return [...select.selectedOptions].length === wanted.size ? 'filled' : 'failed';
  }
  const option = findOption(record.options, fill.optionValue, fill.value);
  if (!(option?.element instanceof HTMLOptionElement)) return 'failed';
  setValue(select, option.element.value);
  if (select.selectedIndex !== option.element.index) select.selectedIndex = option.element.index;
  notifyChange(select);
  return select.selectedIndex === option.element.index ? 'filled' : 'failed';
}

/** Clicks a box the way a person does; when the page stops the click, sets it directly. */
function toggleBox(box: HTMLInputElement, checked: boolean): boolean {
  if (box.checked === checked) return true;
  box.click();
  if (box.checked !== checked) {
    setChecked(box, checked);
    notifyChange(box);
  }
  return box.checked === checked;
}

export function fillRadios(record: FieldRecord, fill: FieldFill): FillOutcome {
  const option = findOption(record.options, fill.optionValue, fill.value);
  if (!(option?.element instanceof HTMLInputElement)) return 'failed';
  return toggleBox(option.element, true) ? 'filled' : 'failed';
}

export function fillCheckbox(record: FieldRecord, fill: FieldFill): FillOutcome {
  const box = record.element;
  if (!(box instanceof HTMLInputElement) || fill.checked === undefined) return 'failed';
  return toggleBox(box, fill.checked) ? 'filled' : 'failed';
}

export function fillCheckboxes(record: FieldRecord, fill: FieldFill): FillOutcome {
  const wanted = new Set(fill.optionValues ?? []);
  let ok = true;
  for (const o of record.options) {
    if (o.element instanceof HTMLInputElement) ok = toggleBox(o.element, wanted.has(o.value)) && ok;
  }
  return ok && wanted.size > 0 ? 'filled' : 'failed';
}

/** The bytes of a file the worker handed over. */
export function fileFrom(payload: FilePayload): File {
  const binary = atob(payload.base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return new File([bytes], payload.name, { type: payload.type, lastModified: Date.now() });
}

/** Puts a file into an upload field: a DataTransfer's file list, then the change event. */
export function fillFile(el: Element, file: File): FillOutcome {
  if (!(el instanceof HTMLInputElement) || el.type !== 'file') return 'failed';
  const transfer = new DataTransfer();
  transfer.items.add(file);
  el.files = transfer.files;
  fire(el, new Event('input', { bubbles: true, composed: true }));
  fire(el, new Event('change', { bubbles: true }));
  return el.files[0]?.name === file.name ? 'filled' : 'failed';
}

const SUBMIT_WORDS = /\b(submit|apply|send|next|continue|save|finish|confirm|review)\b|absenden|bewerb|weiter|senden|speichern|küld|tovább|jelentkez|mentés|beküld/i;

/**
 * Whether the autofill may click an element: an option of a list, or a control that only opens a
 * list (a button of type "button" with aria-haspopup="listbox", a combobox). Never a submit
 * button, a link, or anything that reads like "Submit", "Next" or "Apply".
 */
export function isSafeToClick(el: Element): boolean {
  if (el.getAttribute('role') === 'option' || el.getAttribute('role') === 'radio') return el.closest('a[href], form button[type="submit"]') === null;
  if (el instanceof HTMLAnchorElement || el.closest('a[href]') !== null) return false;
  if (el instanceof HTMLInputElement) return el.type === 'text' || el.type === 'search' || el.type === '' || el.getAttribute('role') === 'combobox';
  if (el instanceof HTMLButtonElement) {
    if (el.type !== 'button') return false;
    if (el.getAttribute('aria-haspopup') !== 'listbox') return false;
    return !SUBMIT_WORDS.test(el.getAttribute('aria-label') ?? '');
  }
  return el.getAttribute('role') === 'combobox';
}

/** A person's click: pointer and mouse events, then click (custom dropdowns listen to either). */
function personClick(el: Element): boolean {
  if (!isSafeToClick(el)) return false;
  const init = { bubbles: true, composed: true, cancelable: true };
  const pointer = (type: string): Event => (typeof PointerEvent === 'function' ? new PointerEvent(type, init) : new MouseEvent(type, init));
  fire(el, pointer('pointerdown'));
  fire(el, new MouseEvent('mousedown', init));
  fire(el, pointer('pointerup'));
  fire(el, new MouseEvent('mouseup', init));
  if (el instanceof HTMLElement) el.click();
  else fire(el, new MouseEvent('click', init));
  return true;
}

const sleep = (ms: number): Promise<void> =>
  new Promise((resolve) => {
    setTimeout(resolve, ms);
  });

/** Waits until the control's listbox shows an option that fits, or gives up. */
async function waitForOption(control: Element, value: string | undefined, label: string | undefined, loose: boolean): Promise<ScannedOption | undefined> {
  const deadline = Date.now() + LISTBOX_WAIT_MS;
  for (;;) {
    const listbox = listboxOf(control) ?? openListboxNear(control);
    if (listbox !== null) {
      const found = findOption(listboxOptions(listbox), value, label, loose);
      if (found !== undefined) return found;
    }
    if (Date.now() >= deadline) return undefined;
    await sleep(POLL_MS);
  }
}

/** A listbox that opened without aria-controls: the visible one in the control's tree. */
function openListboxNear(control: Element): Element | null {
  const root = control.getRootNode() as Document | ShadowRoot;
  const boxes = [...root.querySelectorAll('[role="listbox"]')].filter((b) => b.getClientRects().length > 0 || !b.hasAttribute('hidden'));
  return boxes.length === 1 ? (boxes[0] ?? null) : null;
}

function shows(control: Element, label: string): boolean {
  const text = control instanceof HTMLInputElement ? control.value : readableText(control);
  return normalise(text).includes(normalise(label)) && normalise(label) !== '';
}

/** Closes a dropdown that was opened but could not be used (Escape, the way a person would). */
function closeDropdown(control: Element): void {
  fire(control, new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, composed: true }));
}

/**
 * An editable combobox: an option in the list when it is there (typing the label first when
 * the list filters as one types), else the text itself when the box takes free text.
 */
export async function fillCombobox(record: FieldRecord, fill: FieldFill): Promise<FillOutcome> {
  const input = record.element;
  if (!(input instanceof HTMLInputElement)) return 'failed';
  const label = fill.value ?? '';
  if (input.list !== null) return fillText(input, label);
  let option = findOption(record.options, fill.optionValue, label, true);
  if (option?.element?.isConnected !== true) {
    if (label === '') return 'failed';
    setValue(input, label);
    fire(input, new FocusEvent('focus'));
    fire(input, new InputEvent('input', { bubbles: true, composed: true, inputType: 'insertText', data: label }));
    option = await waitForOption(input, fill.optionValue, label, true);
  } else {
    personClick(input);
  }
  if (option?.element instanceof Element && personClick(option.element)) {
    await sleep(POLL_MS);
    if (shows(input, option.label) || option.element.getAttribute('aria-selected') === 'true') return 'filled';
  }
  // No list, or no fitting option: the typed text stays when the box keeps it.
  closeDropdown(input);
  fire(input, new Event('change', { bubbles: true }));
  return input.value.trim() !== '' ? 'filled' : 'failed';
}

/** A select-only dropdown (a button that opens a listbox): open it, click the option. */
export async function fillListbox(record: FieldRecord, fill: FieldFill): Promise<FillOutcome> {
  const control = record.element;
  if (!personClick(control)) return 'failed';
  const option = await waitForOption(control, fill.optionValue, fill.value, false);
  if (option?.element instanceof Element && personClick(option.element)) {
    await sleep(POLL_MS);
    if (shows(control, option.label) || option.element.getAttribute('aria-selected') === 'true') return 'filled';
  }
  closeDropdown(control);
  return 'failed';
}

export function fillAriaRadios(record: FieldRecord, fill: FieldFill): FillOutcome {
  const option = findOption(record.options, fill.optionValue, fill.value);
  if (option?.element === null || option === undefined) return 'failed';
  if (option.element.getAttribute('aria-checked') === 'true') return 'filled';
  personClick(option.element);
  return option.element.getAttribute('aria-checked') === 'true' ? 'filled' : 'failed';
}
