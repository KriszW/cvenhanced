import { afterEach, describe, expect, it } from 'vitest';
import { resolveLabel } from './labels';
import { scanDocument } from './scan';

function mount(html: string): HTMLElement {
  document.body.innerHTML = html;
  return document.body;
}

afterEach(() => {
  document.body.replaceChildren();
});

const labelOf = (selector: string, root: ParentNode = document): string => {
  const el = root.querySelector(selector);
  if (el === null) throw new Error(`no ${selector}`);
  return resolveLabel(el).label;
};

describe('label resolution', () => {
  it('reads label[for] and a wrapping label, without the required mark or the options of a wrapped select', () => {
    mount(`
      <label for="fn">First name <span>*</span></label><input id="fn">
      <label>Country: <select id="c"><option>Hungary</option><option>Austria</option></select></label>
    `);
    expect(labelOf('#fn')).toBe('First name');
    expect(resolveLabel(document.querySelector('#fn')!).starred).toBe(true);
    expect(labelOf('#c')).toBe('Country');
  });

  it('prefers aria-labelledby, and reports aria-label as the accessible name when it differs', () => {
    mount(`
      <span id="q">Resume/CV *</span><label for="cv">Attach</label><input id="cv" type="file" aria-labelledby="q">
      <label for="e">E-mail</label><input id="e" aria-label="Your e-mail address">
    `);
    expect(labelOf('#cv')).toBe('Resume/CV');
    const email = resolveLabel(document.querySelector('#e')!);
    expect(email.label).toBe('E-mail');
    expect(email.ariaLabel).toBe('Your e-mail address');
  });

  it('falls back to aria-label, the text right before the control, and keeps the placeholder apart', () => {
    mount(`
      <input id="a" aria-label="Phone number">
      <div class="q"><div class="question">Why do you want to join us?</div><textarea id="t" placeholder="A few sentences"></textarea></div>
    `);
    expect(labelOf('#a')).toBe('Phone number');
    const why = resolveLabel(document.querySelector('#t')!);
    expect(why.label).toBe('Why do you want to join us?');
    expect(why.placeholder).toBe('A few sentences');
  });

  it('uses the legend of a fieldset for a radio group and for a lone control in it, not for a fieldset of many', () => {
    mount(`
      <fieldset id="g"><legend>Are you willing to relocate?</legend>
        <label><input type="radio" name="r" value="y"> Yes</label><label><input type="radio" name="r" value="n"> No</label>
      </fieldset>
      <fieldset><legend>Salary expectation</legend><input id="s"></fieldset>
      <fieldset><legend>Personal details</legend><input id="x" placeholder="City"><input id="y"></fieldset>
    `);
    const first = document.querySelector('input[name="r"]')!;
    expect(resolveLabel(first, document.querySelector('#g')).label).toBe('Are you willing to relocate?');
    expect(labelOf('#s')).toBe('Salary expectation');
    expect(labelOf('#x')).toBe('');
  });

  it('reads a Workday-style data-automation-id label, even for a control inside a component', () => {
    mount(`
      <div data-automation-id="formField-legalNameSection_firstName">
        <label data-automation-id="formLabel">Given Name(s)<abbr>*</abbr></label>
        <x-text id="host"></x-text>
      </div>`);
    const host = document.querySelector('#host')!;
    const input = host.attachShadow({ mode: 'open' }).appendChild(document.createElement('input'));
    const info = resolveLabel(input);
    expect(info.label).toBe('Given Name(s)');
    expect(info.starred).toBe(true);
  });

  it('reads the light-DOM label of a component host for the control in its shadow root', () => {
    mount('<label for="city-field">City</label><x-field id="city-field"></x-field>');
    const input = document.querySelector('#city-field')!.attachShadow({ mode: 'open' }).appendChild(document.createElement('input'));
    expect(resolveLabel(input).label).toBe('City');
  });

  it('reads help text from aria-describedby', () => {
    mount('<label for="p">Phone</label><input id="p" aria-describedby="h"><small id="h">With the country code</small>');
    expect(resolveLabel(document.querySelector('#p')!).helpText).toBe('With the country code');
  });
});

describe('scanning a form', () => {
  it('describes text fields, selects, radio groups, checkbox groups and uploads in page order', () => {
    mount(`
      <form>
        <h2>Personal information</h2>
        <label for="fn">First name *</label><input id="fn" name="first_name" autocomplete="given-name" maxlength="50">
        <label for="em">Email</label><input id="em" type="email" required>
        <label for="c">Country</label><select id="c" name="country"><option value="">Select…</option><option value="HU">Hungary</option></select>
        <fieldset><legend>Remote work?</legend>
          <label><input type="radio" name="remote" value="yes"> Yes</label><label><input type="radio" name="remote" value="no"> No</label>
        </fieldset>
        <fieldset><legend>Languages</legend>
          <label><input type="checkbox" name="lang_en" value="en"> English</label><label><input type="checkbox" name="lang_hu" value="hu"> Hungarian</label>
        </fieldset>
        <label><input type="checkbox" name="licence"> I have a driving licence</label>
        <label for="cv">Resume</label><input id="cv" type="file" accept=".pdf">
        <input type="hidden" name="token" value="x"><input type="password" name="pw"><button type="submit">Send</button>
      </form>`);
    const { records, kept } = scanDocument(document, false);
    expect(kept).toEqual([]);
    expect(records.map((r) => [r.field.key, r.field.type, r.field.label])).toEqual([
      ['k0', 'text', 'First name'],
      ['k1', 'email', 'Email'],
      ['k2', 'select', 'Country'],
      ['k3', 'radio', 'Remote work?'],
      ['k4', 'checkbox_group', 'Languages'],
      ['k5', 'checkbox', 'I have a driving licence'],
      ['k6', 'file', 'Resume'],
    ]);
    const [first, email, country, remote, languages, , cv] = records.map((r) => r.field);
    expect(first).toMatchObject({ name: 'first_name', id_attr: 'fn', required: true, max_length: 50, autocomplete_attr: 'given-name', section_heading: 'Personal information' });
    expect(email?.required).toBe(true);
    expect(country?.options).toEqual([{ value: '', label: 'Select…' }, { value: 'HU', label: 'Hungary' }]);
    expect(remote?.options).toEqual([{ value: 'yes', label: 'Yes' }, { value: 'no', label: 'No' }]);
    expect(languages?.options).toEqual([{ value: 'en', label: 'English' }, { value: 'hu', label: 'Hungarian' }]);
    expect(cv?.accept).toBe('.pdf');
    // Nothing of what the fields hold is sent when they are empty.
    expect(records.every((r) => r.field.current_value === undefined)).toBe(true);
  });

  it('leaves fields that hold a value out, unless the owner asks to overwrite them (then with their value)', () => {
    mount(`
      <label for="fn">First name</label><input id="fn" value="Sam">
      <label for="ln">Last name</label><input id="ln">
      <label for="c">Country</label><select id="c"><option value="">--</option><option value="AT" selected>Austria</option></select>
      <label for="y">Yes or no</label><select id="y"><option value="1">Yes</option><option value="0">No</option></select>`);
    const kept = scanDocument(document, false);
    expect(kept.records.map((r) => r.field.label)).toEqual(['Last name', 'Yes or no']);
    expect(kept.kept.map((r) => r.field.label)).toEqual(['First name', 'Country']);
    const overwrite = scanDocument(document, true);
    expect(overwrite.records.map((r) => [r.field.label, r.field.current_value])).toEqual([
      ['First name', 'Sam'],
      ['Last name', undefined],
      ['Country', 'AT'],
      ['Yes or no', undefined],
    ]);
  });

  it('reads only what shows now: hidden steps, disabled and decoy fields stay out', () => {
    mount(`
      <section><label for="a">Given name</label><input id="a"></section>
      <section hidden><label for="b">Why us?</label><textarea id="b"></textarea></section>
      <div style="display:none"><label for="c">Family name</label><input id="c"></div>
      <label for="d">Locked</label><input id="d" disabled>
      <input id="e" aria-hidden="true" tabindex="-1" name="website_hp">`);
    expect(scanDocument(document, false).records.map((r) => r.field.label)).toEqual(['Given name']);
  });

  it('enters open shadow roots and reads custom dropdowns with their options', () => {
    mount(`
      <div data-automation-id="formField-country"><label data-automation-id="formLabel">Country</label><x-select id="host"></x-select></div>
      <label for="loc">Location</label><input id="loc" role="combobox" aria-controls="places"><ul id="places" role="listbox"><li role="option">Budapest, Hungary</li></ul>`);
    const shadow = document.querySelector('#host')!.attachShadow({ mode: 'open' });
    const button = shadow.appendChild(document.createElement('button'));
    button.type = 'button';
    button.setAttribute('aria-haspopup', 'listbox');
    button.setAttribute('aria-controls', 'opts');
    button.textContent = 'Select One';
    const list = shadow.appendChild(document.createElement('ul'));
    list.id = 'opts';
    list.setAttribute('role', 'listbox');
    list.hidden = true;
    for (const name of ['Austria', 'Hungary']) {
      const option = list.appendChild(document.createElement('li'));
      option.setAttribute('role', 'option');
      option.textContent = name;
    }
    const fields = scanDocument(document, false).records.map((r) => r.field);
    expect(fields).toEqual([
      expect.objectContaining({ label: 'Country', type: 'combobox', options: [{ value: 'Austria', label: 'Austria' }, { value: 'Hungary', label: 'Hungary' }] }),
      expect.objectContaining({ label: 'Location', type: 'combobox', options: [{ value: 'Budapest, Hungary', label: 'Budapest, Hungary' }] }),
    ]);
  });

  it('names the origins of child frames, and stops at 300 fields', () => {
    mount(`<iframe src="https://boards.example.com/embed/1"></iframe>${'<label>Q<input></label>'.repeat(305)}`);
    const result = scanDocument(document, false);
    expect(result.childFrames).toEqual(['https://boards.example.com']);
    expect(result.records).toHaveLength(300);
    expect(result.truncated).toBe(5);
  });

  it('flags sensitive questions with its own check', () => {
    mount(`<label for="g">Gender</label><select id="g"><option>Male</option><option>Female</option></select><label for="n">Name</label><input id="n">`);
    expect(scanDocument(document, false).records.map((r) => [r.field.label, r.sensitive])).toEqual([
      ['Gender', true],
      ['Name', false],
    ]);
  });
});
