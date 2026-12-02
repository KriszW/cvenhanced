import { describe, expect, it } from 'vitest';
import { parse } from '../../test/helpers';
import { classifyHeading, isExtraLabel, splitSections } from './sections';
import { collectBlocks, htmlToText, textToBlocks } from './text';

const split = (html: string) => splitSections(collectBlocks(parse(html).body));

describe('classifyHeading', () => {
  it.each([
    // English
    ['Requirements', 'requirements'],
    ['What you will bring:', 'requirements'],
    ['Who you are', 'requirements'],
    ['Must-have skills', 'requirements'],
    ['Nice to have', 'nice_to_have'],
    ['Preferred qualifications', 'nice_to_have'],
    ['Bonus points', 'nice_to_have'],
    ['Responsibilities', 'responsibilities'],
    ["What you'll do", 'responsibilities'],
    ['What You’ll Do', 'responsibilities'],
    ['Benefits & perks', 'benefits'],
    ['What we offer', 'benefits'],
    ["What you'll get", 'benefits'],
    // Hungarian
    ['Elvárások', 'requirements'],
    ['Amit elvárunk tőled:', 'requirements'],
    ['Előnyt jelent', 'nice_to_have'],
    ['Előny', 'nice_to_have'],
    ['Feladatok', 'responsibilities'],
    ['Főbb feladataid', 'responsibilities'],
    ['Amit kínálunk', 'benefits'],
    ['Juttatások', 'benefits'],
    // German
    ['Anforderungen', 'requirements'],
    ['Ihr Profil', 'requirements'],
    ['Das bringst du mit', 'requirements'],
    ['Wünschenswert', 'nice_to_have'],
    ['Von Vorteil', 'nice_to_have'],
    ['Ihre Aufgaben', 'responsibilities'],
    ['Deine Aufgaben', 'responsibilities'],
    ['Wir bieten', 'benefits'],
    ['Was wir dir bieten', 'benefits'],
  ] as const)('%s → %s', (heading, expected) => {
    expect(classifyHeading(heading)).toBe(expected);
  });

  it.each(['About us', 'Über uns', 'Rólunk', 'Our story', 'About the role', 'A very long heading that goes on and on about our company history and is not a section heading at all'])(
    '%s → none',
    (heading) => {
      expect(classifyHeading(heading)).toBeNull();
    },
  );

  it('knows labels of extra facts', () => {
    expect(isExtraLabel('Application deadline')).toBe(true);
    expect(isExtraLabel('Jelentkezési határidő')).toBe(true);
    expect(isExtraLabel('Bewerbungsfrist')).toBe(true);
    expect(isExtraLabel('Ansprechpartnerin')).toBe(true);
    expect(isExtraLabel('Our mission')).toBe(false);
  });
});

describe('splitSections', () => {
  it('splits an English description by headings and lists', () => {
    const out = split(`
      <p>We build tools for farmers.</p>
      <h3>Responsibilities</h3><ul><li>Ship features</li><li>Review code</li></ul>
      <h3>Requirements</h3><ul><li>Go</li><li>SQL<ul><li>PostgreSQL in particular</li></ul></li></ul>
      <h3>Nice to have</h3><ul><li>Kubernetes</li></ul>
      <h3>Benefits</h3><ul><li>Remote work</li></ul>
      <h3>About us</h3><ul><li>Founded in 2020</li></ul>`);
    expect(out.responsibilities).toEqual(['Ship features', 'Review code']);
    expect(out.requirements).toEqual(['Go', 'SQL', 'PostgreSQL in particular']);
    expect(out.nice_to_have).toEqual(['Kubernetes']);
    expect(out.benefits).toEqual(['Remote work']);
  });

  it('splits a Hungarian description with bold headings and bullet lines', () => {
    const out = split(`
      <p><strong>Feladatok:</strong></p>
      <p>• Ügyfelek kiszolgálása<br>• Számlák kezelése</p>
      <p><strong>Elvárások:</strong></p>
      <p>- Középfokú végzettség<br>- Precizitás</p>
      <p><strong>Előnyt jelent:</strong></p>
      <p>- Német nyelvtudás</p>
      <p><strong>Amit kínálunk:</strong></p>
      <p>- Rugalmas munkaidő</p>
      <p>Jelentkezési határidő: 2026. december 15.</p>`);
    expect(out.responsibilities).toEqual(['Ügyfelek kiszolgálása', 'Számlák kezelése']);
    expect(out.requirements).toEqual(['Középfokú végzettség', 'Precizitás']);
    expect(out.nice_to_have).toEqual(['Német nyelvtudás']);
    expect(out.benefits).toEqual(['Rugalmas munkaidő']);
    expect(out.extra_info).toContainEqual({ label: 'Jelentkezési határidő', value: '2026. december 15.' });
  });

  it('splits a German description, with headings as short lines ending in a colon', () => {
    const out = split(`
      <div>Ihre Aufgaben:<br>- Planung von Touren<br>- Abstimmung mit Fahrern</div>
      <div>Ihr Profil:<br>- Ausbildung als Kaufmann/-frau<br>- Führerschein Klasse B</div>
      <div>Wünschenswert:<br>- Erfahrung mit SAP</div>
      <div>Wir bieten:<br>- 30 Tage Urlaub</div>
      <dl><dt>Bewerbungsfrist</dt><dd>15.12.2026</dd><dt>Ansprechpartner</dt><dd>Alex Example</dd></dl>`);
    expect(out.responsibilities).toEqual(['Planung von Touren', 'Abstimmung mit Fahrern']);
    expect(out.requirements).toEqual(['Ausbildung als Kaufmann/-frau', 'Führerschein Klasse B']);
    expect(out.nice_to_have).toEqual(['Erfahrung mit SAP']);
    expect(out.benefits).toEqual(['30 Tage Urlaub']);
    expect(out.extra_info).toEqual([
      { label: 'Bewerbungsfrist', value: '15.12.2026' },
      { label: 'Ansprechpartner', value: 'Alex Example' },
    ]);
  });

  it('takes "Requirements: X" and a labelled heading followed by its value', () => {
    const out = split(`<p>Requirements: a driving licence</p><h4>Application deadline</h4><p>31 January 2027</p>`);
    expect(out.requirements).toEqual(['a driving licence']);
    expect(out.extra_info).toEqual([{ label: 'Application deadline', value: '31 January 2027' }]);
  });

  it('keeps text before any section and under unknown headings out of the sections', () => {
    const out = split(`<p>Intro line</p><ul><li>Loose item</li></ul><h2>Our story</h2><ul><li>Story item</li></ul>`);
    expect(out).toEqual({ requirements: [], nice_to_have: [], responsibilities: [], benefits: [], extra_info: [] });
  });

  it('treats a long bold line inside a section as an item', () => {
    const out = split(`<h3>Requirements</h3><p><b>Five years of experience with distributed systems in production</b></p><ul><li>Go</li></ul>`);
    expect(out.requirements).toEqual(['Five years of experience with distributed systems in production', 'Go']);
  });

  it('reads a plain-text description', () => {
    const out = splitSections(textToBlocks('Intro\nResponsibilities:\n- Plan\n- Build\nRequirements:\n* Patience\n'));
    expect(out.responsibilities).toEqual(['Plan', 'Build']);
    expect(out.requirements).toEqual(['Patience']);
  });

  it('skips hidden elements, scripts and forms', () => {
    const out = split(`<h3>Requirements</h3><ul><li>Seen</li><li hidden>Hidden</li><li style="display:none">Gone</li></ul><script>var x = 1;</script><form><input value="x"></form>`);
    expect(out.requirements).toEqual(['Seen']);
  });
});

describe('htmlToText', () => {
  it('puts blocks on their own lines and list items behind a dash', () => {
    expect(htmlToText('<p>One</p><ul><li>Two</li><li>Three</li></ul><p>Four<br>Five</p>')).toBe('One\n\n- Two\n\n- Three\n\nFour\nFive');
  });

  it('unescapes markup that a page escaped once', () => {
    expect(htmlToText('&lt;p&gt;Hello&lt;/p&gt;&lt;p&gt;World&lt;/p&gt;')).toBe('Hello\n\nWorld');
  });

  it('caps the length', () => {
    expect(htmlToText(`<p>${'a'.repeat(100)}</p>`, 10)).toBe('aaaaaaaaaa');
  });
});
