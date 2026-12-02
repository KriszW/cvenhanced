import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import type { FieldFill } from '../shared/autofill';
import { fileFrom, fillCombobox, fillFile, fillListbox, fillRadios, fillSelect, fillText, findOption, isSafeToClick } from './fill';
import { scanDocument, type FieldRecord } from './scan';

// React checks this flag before it lets act() flush updates in a test environment.
beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

let root: Root | null = null;

afterEach(() => {
  act(() => root?.unmount());
  root = null;
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

function render(ui: React.ReactNode): void {
  const container = document.body.appendChild(document.createElement('div'));
  root = createRoot(container);
  act(() => root?.render(ui));
}

function record(label: string): FieldRecord {
  const found = scanDocument(document, true).records.find((r) => r.field.label === label);
  if (found === undefined) throw new Error(`no field ${label}`);
  return found;
}

const fillOf = (partial: Partial<FieldFill>): FieldFill => ({ key: 'k', action: 'set', source: 'profile', review: false, sensitive: false, ...partial });

/** A form whose fields keep their values in React state, as many application forms do. */
function ReactForm() {
  const [name, setName] = useState('');
  const [country, setCountry] = useState('');
  const [remote, setRemote] = useState('');
  return (
    <form>
      <label htmlFor="name">First name</label>
      <input id="name" value={name} onChange={(e) => setName(e.target.value)} />
      <label htmlFor="country">Country</label>
      <select id="country" value={country} onChange={(e) => setCountry(e.target.value)}>
        <option value="">Select…</option>
        <option value="HU">Hungary</option>
        <option value="AT">Austria</option>
      </select>
      <fieldset>
        <legend>Remote work?</legend>
        <label>
          <input type="radio" name="remote" value="yes" checked={remote === 'yes'} onChange={() => setRemote('yes')} /> Yes
        </label>
        <label>
          <input type="radio" name="remote" value="no" checked={remote === 'no'} onChange={() => setRemote('no')} /> No
        </label>
      </fieldset>
      <output data-testid="state">{JSON.stringify({ name, country, remote })}</output>
    </form>
  );
}

const state = (): unknown => JSON.parse(document.querySelector('[data-testid="state"]')?.textContent ?? '{}');

describe('filling the way frameworks notice', () => {
  it('types through the native setter, so React state follows (a plain assignment would not)', () => {
    render(<ReactForm />);
    const input = document.querySelector<HTMLInputElement>('#name')!;
    act(() => {
      input.value = 'Plain';
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    // React's value tracker swallowed the plain assignment: no change seen.
    expect(state()).toMatchObject({ name: '' });

    act(() => {
      expect(fillText(input, 'Jordan')).toBe('filled');
    });
    expect(state()).toMatchObject({ name: 'Jordan' });
    expect(input.value).toBe('Jordan');
  });

  it('chooses a select option and a radio button so React state follows', () => {
    render(<ReactForm />);
    act(() => {
      expect(fillSelect(record('Country'), fillOf({ action: 'select', optionValue: 'HU', value: 'Hungary' }))).toBe('filled');
    });
    act(() => {
      expect(fillRadios(record('Remote work?'), fillOf({ action: 'select', optionValue: 'yes', value: 'Yes' }))).toBe('filled');
    });
    expect(state()).toEqual({ name: '', country: 'HU', remote: 'yes' });
  });

  it('finds an option by its label when the value is gone, and a suggestion that starts with the text', () => {
    const options = [
      { value: '1', label: 'Budapest, Hungary', element: null },
      { value: '2', label: 'Vienna, Austria', element: null },
    ];
    expect(findOption(options, 'x', 'Vienna, Austria')?.value).toBe('2');
    expect(findOption(options, undefined, 'Budapest')).toBeUndefined();
    expect(findOption(options, undefined, 'Budapest', true)?.value).toBe('1');
  });

  it('writes dates and months in the format the inputs take', () => {
    document.body.innerHTML = '<input id="d" type="date"><input id="m" type="month">';
    expect(fillText(document.querySelector('#d')!, '2027-02-01')).toBe('filled');
    expect(fillText(document.querySelector('#m')!, '2027-02')).toBe('filled');
    expect(document.querySelector<HTMLInputElement>('#d')!.value).toBe('2027-02-01');
    expect(document.querySelector<HTMLInputElement>('#m')!.value).toBe('2027-02');
  });
});

describe('attaching a file', () => {
  it('builds the file from the bytes the worker sent and puts it in through a DataTransfer, with a change event', async () => {
    const added: File[] = [];
    vi.stubGlobal(
      'DataTransfer',
      class {
        items = { add: (file: File) => added.push(file) };
        get files() {
          return added;
        }
      },
    );
    document.body.innerHTML = '<input id="cv" type="file">';
    const input = document.querySelector<HTMLInputElement>('#cv')!;
    let files: unknown = null;
    // jsdom takes only its own FileList; Chrome takes the DataTransfer's.
    Object.defineProperty(input, 'files', { get: () => files, set: (value: unknown) => (files = value), configurable: true });
    const changed = vi.fn();
    input.addEventListener('change', changed);

    const file = fileFrom({ kind: 'cv', name: 'Jordan Sample - CV.pdf', type: 'application/pdf', base64: btoa('%PDF-1.7 test') });
    expect(fillFile(input, file)).toBe('filled');
    expect(added).toHaveLength(1);
    expect(added[0]?.name).toBe('Jordan Sample - CV.pdf');
    expect(added[0]?.type).toBe('application/pdf');
    expect(await added[0]?.text()).toBe('%PDF-1.7 test');
    expect(changed).toHaveBeenCalledTimes(1);
  });
});

describe('custom dropdowns', () => {
  it('types into a combobox, waits for its suggestions and clicks the one that fits', async () => {
    document.body.innerHTML = `<label for="loc">Location</label><input id="loc" role="combobox" aria-controls="places"><ul id="places" role="listbox"></ul>`;
    const input = document.querySelector<HTMLInputElement>('#loc')!;
    const list = document.querySelector('#places')!;
    input.addEventListener('input', () => {
      setTimeout(() => {
        list.replaceChildren();
        for (const place of ['Budapest, Hungary', 'Berlin, Germany'].filter((p) => p.toLowerCase().includes(input.value.toLowerCase()))) {
          const option = list.appendChild(document.createElement('li'));
          option.setAttribute('role', 'option');
          option.textContent = place;
          option.addEventListener('click', () => {
            input.value = place;
          });
        }
      }, 60);
    });
    expect(await fillCombobox(record('Location'), fillOf({ value: 'Budapest' }))).toBe('filled');
    expect(input.value).toBe('Budapest, Hungary');
  });

  it('opens a dropdown button, chooses its option, and gives up (closing it) when none fits', async () => {
    document.body.innerHTML = `
      <label for="c">Country</label>
      <button id="c" type="button" aria-haspopup="listbox" aria-controls="opts">Select One</button>
      <ul id="opts" role="listbox" hidden><li role="option">Austria</li><li role="option">Hungary</li></ul>`;
    const button = document.querySelector<HTMLButtonElement>('#c')!;
    const list = document.querySelector<HTMLElement>('#opts')!;
    button.addEventListener('click', () => (list.hidden = false));
    for (const option of list.querySelectorAll('li')) option.addEventListener('click', () => (button.textContent = option.textContent));
    const country = record('Country');
    expect(await fillListbox(country, fillOf({ action: 'select', optionValue: 'Hungary', value: 'Hungary' }))).toBe('filled');
    expect(button.textContent).toBe('Hungary');
    const escape = vi.fn();
    button.addEventListener('keydown', escape);
    expect(await fillListbox(country, fillOf({ action: 'select', optionValue: 'Portugal', value: 'Portugal' }))).toBe('failed');
    expect(escape).toHaveBeenCalled();
  });
});

describe('what the autofill may click', () => {
  it('clicks options and dropdown buttons, never a submit button, a link or a button that reads like Next', () => {
    document.body.innerHTML = `
      <form>
        <button id="submit" type="submit">Send</button>
        <button id="default">Apply</button>
        <button id="next" type="button" aria-haspopup="listbox" aria-label="Next step">Next</button>
        <button id="drop" type="button" aria-haspopup="listbox">Select One</button>
        <a id="link" href="/next" role="option">Next</a>
        <ul role="listbox"><li id="option" role="option">Hungary</li></ul>
        <input id="text" type="text">
      </form>`;
    const at = (id: string) => document.getElementById(id)!;
    expect(isSafeToClick(at('submit'))).toBe(false);
    // A button without a type inside a form submits it.
    expect(isSafeToClick(at('default'))).toBe(false);
    expect(isSafeToClick(at('next'))).toBe(false);
    expect(isSafeToClick(at('link'))).toBe(false);
    expect(isSafeToClick(at('drop'))).toBe(true);
    expect(isSafeToClick(at('option'))).toBe(true);
    expect(isSafeToClick(at('text'))).toBe(true);
  });
});
