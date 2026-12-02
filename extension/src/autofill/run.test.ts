import { afterEach, describe, expect, it, vi } from 'vitest';
import type { FieldFill } from '../shared/autofill';
import { fillMarks } from '../theme';
import { FrameRun } from './run';
import { scanDocument } from './scan';

afterEach(() => {
  document.body.replaceChildren();
  vi.useRealTimers();
});

const FORM = `
  <form id="f">
    <label for="fn">First name *</label><input id="fn" required>
    <label for="em">Email</label><input id="em" type="email" value="old@example.com">
    <label for="c">Country</label><select id="c"><option value="">Select…</option><option value="HU">Hungary</option></select>
    <fieldset><legend>Remote work?</legend>
      <label><input type="radio" name="r" value="yes"> Yes</label><label><input type="radio" name="r" value="no" checked> No</label>
    </fieldset>
    <label for="why">Why do you want to join us? *</label><textarea id="why" required></textarea>
    <label for="g">Gender</label><select id="g"><option value="">Please select</option><option value="m">Male</option><option value="f">Female</option></select>
    <label for="dob">Date of birth</label><input id="dob" type="date">
    <label for="heard">How did you hear about us?</label><input id="heard">
    <label><input type="checkbox" name="consent" required> I agree to the privacy policy *</label>
  </form>`;

function setUp(overwrite: boolean) {
  document.body.innerHTML = FORM;
  const scan = scanDocument(document, overwrite);
  const keyOf = (label: string): string => {
    const found = [...scan.records, ...scan.kept].find((r) => r.field.label === label);
    if (found === undefined) throw new Error(`no ${label}`);
    return found.key;
  };
  return { scan, keyOf, run: new FrameRun('run-1', scan.records, scan.kept) };
}

const value = (selector: string): string => document.querySelector<HTMLInputElement>(selector)!.value;

function plan(keyOf: (label: string) => string): FieldFill[] {
  return [
    { key: keyOf('First name'), action: 'set', value: 'Jordan', source: 'profile', review: false, sensitive: false },
    { key: keyOf('Email'), action: 'set', value: 'jordan@example.com', source: 'profile', review: true, sensitive: false, reason: 'REPLACES_CURRENT_VALUE' },
    { key: keyOf('Country'), action: 'select', optionValue: 'HU', value: 'Hungary', source: 'profile', review: false, sensitive: false },
    { key: keyOf('Remote work?'), action: 'select', optionValue: 'yes', value: 'Yes', source: 'profile', review: false, sensitive: false },
    { key: keyOf('Why do you want to join us?'), action: 'set', value: 'Calm payment services.', source: 'ai_draft', review: true, sensitive: false },
    // A plan that would fill a sensitive question: the script's own check still refuses it.
    { key: keyOf('Gender'), action: 'select', optionValue: 'f', value: 'Female', source: 'profile', review: false, sensitive: false },
    { key: keyOf('Date of birth'), action: 'skip', source: 'none', review: false, sensitive: true, reason: 'SENSITIVE_QUESTION' },
    { key: keyOf('How did you hear about us?'), action: 'skip', source: 'none', review: false, sensitive: false, reason: 'NO_DATA' },
    { key: keyOf('I agree to the privacy policy'), action: 'skip', source: 'none', review: true, sensitive: false, reason: 'CONSENT_REQUIRED' },
  ];
}

describe('one fill of a frame', () => {
  it('fills, keeps what the owner typed (overwrite off), and never touches a sensitive question, whatever the plan says', async () => {
    const { run, keyOf } = setUp(false);
    await run.apply(plan(keyOf), [], false);
    expect(value('#fn')).toBe('Jordan');
    expect(value('#em')).toBe('old@example.com');
    expect(value('#c')).toBe('HU');
    // The page's own default ("No") counts as filled: kept.
    expect(document.querySelector<HTMLInputElement>('input[value="no"]')!.checked).toBe(true);
    expect(value('#why')).toBe('Calm payment services.');
    expect(value('#g')).toBe('');
    expect(value('#dob')).toBe('');
    expect(run.counts()).toEqual({ filled: 2, review: 1, sensitive: 2, missing: 1 });
    expect(run.attention()).toBe(4);
  });

  it('replaces values with "overwrite filled fields", marked for review', async () => {
    const { run, keyOf } = setUp(true);
    await run.apply(plan(keyOf), [], true);
    expect(value('#em')).toBe('jordan@example.com');
    expect(document.querySelector<HTMLInputElement>('input[value="yes"]')!.checked).toBe(true);
    expect(run.counts()).toMatchObject({ review: 2, sensitive: 2 });
  });

  it('marks fields in the theme colours, and the owner filling a missing field takes its red mark away', async () => {
    const { run, keyOf } = setUp(false);
    const changed = vi.fn();
    run.setOnChange(changed);
    await run.apply(plan(keyOf), [], false);
    // The outline as the browser writes it back (colours may come back as rgb()).
    const as = (outline: string): string => {
      const probe = document.createElement('div');
      probe.style.setProperty('outline', outline);
      return probe.style.getPropertyValue('outline');
    };
    const outline = (selector: string) => document.querySelector<HTMLElement>(selector)!.style.getPropertyValue('outline');
    expect(outline('#fn')).toBe(as(`2px solid ${fillMarks.filled}`));
    expect(outline('#why')).toBe(as(`3px solid ${fillMarks.review}`));
    expect(outline('#g')).toBe(as(`2px dashed ${fillMarks.sensitive}`));
    const consent = document.querySelector<HTMLInputElement>('input[name="consent"]')!;
    expect(consent.style.getPropertyValue('outline')).toBe(as(`3px solid ${fillMarks.missing}`));

    consent.click();
    expect(run.counts().missing).toBe(0);
    expect(consent.style.getPropertyValue('outline')).toBe('');
    expect(changed).toHaveBeenCalled();
  });

  it('puts every value back on undo, with the events frameworks listen to, and takes the marks away', async () => {
    const { run, keyOf } = setUp(true);
    const input = vi.fn();
    document.querySelector('#fn')!.addEventListener('input', input);
    await run.apply(plan(keyOf), [], true);
    expect(run.undo()).toBe(5);
    expect(value('#fn')).toBe('');
    expect(value('#em')).toBe('old@example.com');
    expect(value('#c')).toBe('');
    expect(document.querySelector<HTMLInputElement>('input[value="no"]')!.checked).toBe(true);
    expect(value('#why')).toBe('');
    expect(input).toHaveBeenCalledTimes(2);
    expect(document.querySelector<HTMLElement>('#fn')!.style.getPropertyValue('outline')).toBe('');
  });

  it('stops any form submission while it fills', async () => {
    const { run, keyOf } = setUp(false);
    const submitted = vi.fn();
    document.querySelector('#f')!.addEventListener('submit', submitted);
    document.querySelector('#fn')!.addEventListener('change', () => {
      // A page handler that submits on change.
      document.querySelector<HTMLFormElement>('#f')!.requestSubmit();
    });
    await run.apply(plan(keyOf), [], false);
    expect(submitted).not.toHaveBeenCalled();
  });

  it('collects the owner answers to open questions, never a sensitive question, a consent or a profile value', async () => {
    const { run, keyOf } = setUp(false);
    await run.apply(plan(keyOf), [], false);
    document.querySelector<HTMLTextAreaElement>('#why')!.value = 'Edited by me.';
    document.querySelector<HTMLInputElement>('#heard')!.value = 'A former colleague';
    document.querySelector<HTMLSelectElement>('#g')!.value = 'f';
    document.querySelector<HTMLInputElement>('input[name="consent"]')!.checked = true;
    expect(run.collect()).toEqual([
      { question: 'Why do you want to join us?', answer: 'Edited by me.', field_type: 'textarea', was_ai_draft: true },
      { question: 'How did you hear about us?', answer: 'A former colleague', field_type: 'text', was_ai_draft: false },
    ]);
  });

  it('brings the next field that needs a look into view and focus', async () => {
    const { run, keyOf } = setUp(false);
    await run.apply(plan(keyOf), [], false);
    const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView');
    expect(run.focus(0)).toBe(true);
    expect(document.activeElement?.id).toBe('why');
    expect(scrolled).toHaveBeenCalled();
    expect(run.focus(9)).toBe(false);
  });
});
