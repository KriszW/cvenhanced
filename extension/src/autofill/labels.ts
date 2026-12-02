// Label resolution: what question a form control asks, the way the owner reads it. In order:
// label[for] and a wrapping label (also a label for the shadow host of a component), the
// elements of aria-labelledby, a Workday-style `data-automation-id` field container's label, the
// legend or label of a radio/checkbox group, text right before the control, aria-label, title.
// The placeholder and the help text (aria-describedby, hint elements) are reported separately.
import { FORM_LIMITS } from '../shared/autofill';
import { ancestors, byId, closestAcross, parentAcross, readableText } from './dom';
import { cleanLabel, oneLine } from './text';

export interface LabelInfo {
  label: string;
  /** The accessible name when it differs from the label (aria-label, aria-labelledby). */
  ariaLabel: string;
  placeholder: string;
  helpText: string;
  /** The label marks the field as required ("Email *", "(required)"). */
  starred: boolean;
}

const REQUIRED_MARK = /[*✱∗]\s*:?\s*$|^\s*[*✱∗]|\(\s*(required|kötelező|pflicht(feld)?|erforderlich)\s*\)/i;

const LABEL_MAX = FORM_LIMITS.label;
const CONTROL = 'input, select, textarea, [role="combobox"], [role="radiogroup"], [role="listbox"], button[aria-haspopup="listbox"]';

function idsText(el: Element, attr: string): string {
  const ids = (el.getAttribute(attr) ?? '').split(/\s+/).filter((id) => id !== '');
  return oneLine(ids.map((id) => {
    const target = byId(el, id);
    return target === null || target === el ? '' : readableText(target);
  }).join(' '), LABEL_MAX);
}

/** label[for] and wrapping labels; for a control inside a component, the component host's labels. */
function labelElementsText(el: Element): string {
  const texts: string[] = [];
  if (el instanceof HTMLInputElement || el instanceof HTMLSelectElement || el instanceof HTMLTextAreaElement || el instanceof HTMLButtonElement) {
    for (const label of el.labels ?? []) texts.push(readableText(label));
  }
  if (texts.join('').trim() === '') {
    // A control inside a component: <label for="first-name"> names the host <x-input id="first-name">.
    const root = el.getRootNode();
    if (root instanceof ShadowRoot) {
      const host = root.host;
      if (host.id !== '') {
        const hostRoot = host.getRootNode();
        if (hostRoot instanceof Document || hostRoot instanceof ShadowRoot) {
          for (const label of hostRoot.querySelectorAll('label[for]')) {
            if ((label as HTMLLabelElement).htmlFor === host.id) texts.push(readableText(label));
          }
        }
      }
      const wrapping = closestAcross(host, 'label');
      if (wrapping !== null) texts.push(readableText(wrapping));
      const hostName = idsText(host, 'aria-labelledby') || oneLine(host.getAttribute('aria-label'), LABEL_MAX);
      if (hostName !== '') texts.push(hostName);
    }
  }
  return oneLine(texts.join(' '), LABEL_MAX);
}

/**
 * A Workday-style field container (`data-automation-id="formField-…"`) and its label element
 * (`data-automation-id="formLabel"`, a label, or a legend). It names the question even where the
 * control has a label of its own (an upload's "Select files").
 */
function automationLabel(el: Element): string {
  for (const node of ancestors(el, true)) {
    const id = node.getAttribute('data-automation-id') ?? '';
    if (!/^formField/i.test(id)) continue;
    const label = node.querySelector('[data-automation-id="formLabel"], [data-automation-id="fieldLabel"], legend');
    return label === null ? '' : readableText(label);
  }
  return '';
}

/** The legend of the group's own fieldset, or the name of an ARIA group around it. */
export function groupLabel(el: Element, scope: Element = el): string {
  const fieldset = closestAcross(el, 'fieldset');
  if (fieldset !== null && holdsOneControl(fieldset, scope)) {
    const legend = [...fieldset.children].find((c) => c.tagName === 'LEGEND');
    if (legend !== undefined) return readableText(legend);
  }
  const group = closestAcross(el, '[role="radiogroup"], [role="group"]');
  if (group !== null && holdsOneControl(group, scope)) {
    const name = idsText(group, 'aria-labelledby') || oneLine(group.getAttribute('aria-label'), LABEL_MAX);
    if (name !== '') return name;
  }
  return '';
}

/** Whether an element holds no form control apart from `el` (and what `el` holds): a field's own container. */
function holdsOneControl(container: Element, el: Element): boolean {
  return [...container.querySelectorAll(CONTROL)].every((c) => c === el || c.contains(el) || el.contains(c));
}

/**
 * Text right before the control: a previous sibling's text (`<div>Why …?</div><textarea>`), or
 * the text before the control's own container, as long as the container holds only this control.
 */
function nearbyText(el: Element): string {
  let node: Element = el;
  for (let depth = 0; depth < 4; depth++) {
    let sibling = node.previousElementSibling;
    for (let hops = 0; hops < 3 && sibling !== null; hops++) {
      if (sibling.matches(CONTROL) || sibling.querySelector(CONTROL) !== null) return '';
      // A legend names the whole fieldset (groupLabel), not the control after it.
      if (sibling.tagName === 'LEGEND') return '';
      const text = readableText(sibling, 400);
      if (text !== '' && text.length <= 300) return text;
      sibling = sibling.previousElementSibling;
    }
    const parent = parentAcross(node);
    if (parent === null || !holdsOneControl(parent, el) || parent.tagName === 'FORM' || parent.tagName === 'BODY') return '';
    node = parent;
  }
  return '';
}

/** Hint text: aria-describedby, else a hint/help/description element in the field's container. */
function helpTextOf(el: Element): string {
  const described = idsText(el, 'aria-describedby');
  if (described !== '') return oneLine(described, FORM_LIMITS.helpText);
  const container = parentAcross(el);
  if (container === null || !holdsOneControl(container, el)) return '';
  const hint = container.querySelector('[class*="hint" i], [class*="help" i], [class*="description" i], small');
  return hint === null || hint.contains(el) ? '' : oneLine(readableText(hint), FORM_LIMITS.helpText);
}

/**
 * The label of a control, or of a radio/checkbox group when `group` is the element holding all of
 * its boxes (then the boxes' own labels are its options, not its question).
 */
export function resolveLabel(el: Element, group: Element | null = null): LabelInfo {
  const target = group ?? el;
  const labelledBy = idsText(target, 'aria-labelledby');
  const ariaAttr = oneLine(target.getAttribute('aria-label'), LABEL_MAX);
  const candidates =
    group === null
      ? [automationLabel(el), labelledBy, labelElementsText(el), groupLabelForLoneControl(el), nearbyText(el), ariaAttr, oneLine(el.getAttribute('title'), LABEL_MAX)]
      : [groupLabel(el, group), labelledBy, automationLabel(group), nearbyText(group), ariaAttr];
  const raw = candidates.find((c) => c.trim() !== '') ?? '';
  const label = cleanLabel(raw, LABEL_MAX);
  const accessible = cleanLabel(labelledBy !== '' ? labelledBy : ariaAttr, LABEL_MAX);
  const placeholder = oneLine(el.getAttribute('placeholder') ?? (el.getAttribute('aria-placeholder') ?? ''), FORM_LIMITS.attr);
  return {
    label,
    ariaLabel: accessible !== '' && accessible !== label ? accessible : '',
    placeholder: group === null ? placeholder : '',
    helpText: helpTextOf(target),
    starred: REQUIRED_MARK.test(raw),
  };
}

/** A lone select or text box inside a fieldset whose legend is the question. */
function groupLabelForLoneControl(el: Element): string {
  const fieldset = closestAcross(el, 'fieldset');
  if (fieldset === null || !holdsOneControl(fieldset, el)) return '';
  return groupLabel(el);
}

/** The label text of one option of a radio or checkbox group. */
export function optionLabel(input: Element): string {
  const text = labelElementsText(input) || idsText(input, 'aria-labelledby') || oneLine(input.getAttribute('aria-label'), FORM_LIMITS.optionText);
  if (text !== '') return cleanLabel(text, FORM_LIMITS.optionText);
  // <input type=radio> Yes — text right after the box.
  const next = input.nextSibling;
  return cleanLabel(oneLine(next?.textContent ?? '', FORM_LIMITS.optionText), FORM_LIMITS.optionText);
}
