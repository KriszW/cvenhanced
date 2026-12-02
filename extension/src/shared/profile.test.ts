import { describe, expect, it } from 'vitest';
import { emptyCapture, mergeProfileRead, parseProfileCapture, parseProfileRead, profilePageOf, PROFILE_LIMITS, type ProfileCapture, type ProfileRead } from './profile';

const ALEX = 'https://www.linkedin.com/in/alex-example/';

const capture = (extra: Partial<ProfileCapture> = {}): ProfileCapture => ({
  ...emptyCapture(ALEX),
  name: 'Alex Example',
  experience: [{ company: 'Northwind Analytics', title: 'Engineer', start: '2021-03', description_lines: ['Built things.'] }],
  captured_sections: ['intro', 'experience'],
  ...extra,
});

const read = (page: ProfileRead['page'], c: ProfileCapture, truncated: ProfileRead['truncated'] = []): ProfileRead => ({ page, capture: c, truncated, skipped: {} });

describe('profile addresses', () => {
  it.each([
    ['https://www.linkedin.com/in/alex-example/', ALEX, 'main'],
    ['https://www.linkedin.com/in/alex-example', ALEX, 'main'],
    ['https://linkedin.com/in/Alex-Example/?trk=x#top', ALEX, 'main'],
    ['https://hu.linkedin.com/in/alex-example/details/experience/', ALEX, 'experience'],
    ['https://www.linkedin.com/in/alex-example/details/skills/?detailScreenTabIndex=0', ALEX, 'skills'],
    ['https://www.linkedin.com/in/alex-example/details/certifications/', ALEX, 'certifications'],
  ])('%s is %s, %s', (href, profileUrl, kind) => {
    expect(profilePageOf(href)).toEqual({ profileUrl, kind });
  });

  it.each([
    'http://www.linkedin.com/in/alex-example/',
    'https://www.linkedin.com/jobs/view/123/',
    'https://www.linkedin.com/in/alex-example/recent-activity/all/',
    'https://www.linkedin.com/in/alex-example/details/endorsements/',
    'https://www.linkedin.com/company/northwind/',
    'https://linkedin.com.example.com/in/alex-example/',
    'https://www.example.com/in/alex-example/',
    'not a url',
  ])('%s is no profile page', (href) => {
    expect(profilePageOf(href)).toBeNull();
  });
});

describe('the profile capture checker', () => {
  it('accepts a capture and cleans its text', () => {
    const parsed = parseProfileCapture({
      ...capture(),
      name: '  Alex   Example ',
      headline: '',
      about: 'Line one.\n\n\n\nLine two.',
      skills: ['Go', '  ', 'PostgreSQL'],
      experience: [{ company: 'Northwind Analytics', title: 'Engineer', start: '2021-03', description_lines: ['  Built   things. ', ''] }],
    });
    expect(parsed).toEqual({
      ...capture(),
      name: 'Alex Example',
      about: 'Line one.\n\nLine two.',
      skills: ['Go', 'PostgreSQL'],
    });
    expect(parsed).not.toHaveProperty('headline');
  });

  it('caps long text and orders the sections', () => {
    const parsed = parseProfileCapture({ ...capture(), headline: 'x'.repeat(400), captured_sections: ['experience', 'intro'] });
    expect(parsed?.headline).toHaveLength(PROFILE_LIMITS.headline);
    const dated = parseProfileCapture({ ...capture(), experience: [{ company: 'N', title: 'E', start: '2'.repeat(41), description_lines: [] }] });
    expect(dated?.experience[0]?.start).toHaveLength(PROFILE_LIMITS.date);
    expect(parsed?.captured_sections).toEqual(['intro', 'experience']);
  });

  it.each([
    ['an unknown key', { ...capture(), photo: 'x' }],
    ['another site', { ...capture(), profile_url: 'https://www.example.com/in/alex-example/' }],
    ['an address not normalised', { ...capture(), profile_url: 'https://hu.linkedin.com/in/alex-example/' }],
    ['a details page as the profile', { ...capture(), profile_url: `${ALEX}details/experience/` }],
    ['a position without a start', { ...capture(), experience: [{ company: 'Northwind', title: 'Engineer', start: ' ', description_lines: [] }] }],
    ['a position with an unknown key', { ...capture(), experience: [{ company: 'N', title: 'E', start: '2021', description_lines: [], salary: '1' }] }],
    ['too many lines', { ...capture(), experience: [{ company: 'N', title: 'E', start: '2021', description_lines: Array<string>(51).fill('x') }] }],
    ['too many positions', { ...capture(), experience: Array.from({ length: 101 }, () => ({ company: 'N', title: 'E', start: '2021', description_lines: [] })) }],
    ['a number for a name', { ...capture(), name: 7 }],
    ['null for a missing field', { ...capture(), headline: null }],
    ['a credential address that is not http', { ...capture(), certifications: [{ name: 'C', url: 'javascript:alert(1)' }] }],
    ['an unknown section', { ...capture(), captured_sections: ['endorsements'] }],
    ['a section twice', { ...capture(), captured_sections: ['intro', 'intro'] }],
    ['a list that is not one', { ...capture(), skills: 'Go' }],
  ])('refuses %s', (_name, raw) => {
    expect(parseProfileCapture(raw)).toBeNull();
  });

  it('checks a page reading', () => {
    expect(parseProfileRead(read('main', capture(), ['experience']))).toEqual(read('main', capture(), ['experience']));
    expect(parseProfileRead({ ...read('main', capture()), page: 'endorsements' })).toBeNull();
    expect(parseProfileRead({ ...read('main', capture()), skipped: { experience: -1 } })).toBeNull();
    expect(parseProfileRead({ ...read('main', capture()), skipped: { volunteering: 1 } })).toBeNull();
    expect(parseProfileRead({ ...read('main', capture()), extra: true })).toBeNull();
  });
});

describe('collecting a profile over its pages', () => {
  const fromMain = read('main', capture({ captured_sections: ['intro', 'experience', 'skills'], skills: ['Go'] }), ['experience']);
  const allPositions = capture({
    name: undefined,
    experience: [
      { company: 'Northwind Analytics', title: 'Engineer', start: '2021-03', description_lines: [] },
      { company: 'Example Payments Kft.', title: 'Developer', start: '2018-03', end: '2021-02', description_lines: [] },
    ],
    captured_sections: ['experience'],
  });

  it('a "Show all" page replaces what the profile page showed of its section, nothing else', () => {
    const first = mergeProfileRead(undefined, fromMain, 1);
    expect(first.sources.experience).toEqual({ from: 'main', truncated: true, skipped: 0 });
    const second = mergeProfileRead(first, read('experience', allPositions), 2);
    expect(second.capture.experience).toHaveLength(2);
    expect(second.capture.name).toBe('Alex Example');
    expect(second.capture.skills).toEqual(['Go']);
    expect(second.sources.experience).toEqual({ from: 'details', truncated: false, skipped: 0 });
    expect(second.capture.captured_sections).toEqual(['intro', 'experience', 'skills']);
    expect(second.updatedAt).toBe(2);
    // Reading the profile page again keeps the whole section from its "Show all" page.
    const third = mergeProfileRead(second, fromMain, 3);
    expect(third.capture.experience).toHaveLength(2);
    expect(third.sources.experience?.from).toBe('details');
  });

  it('keeps the last send, and starts over for another profile', () => {
    const sent = { ...mergeProfileRead(undefined, fromMain, 1), sent: { importId: 'i', backendUrl: 'http://localhost:8480', at: 1 } };
    expect(mergeProfileRead(sent, read('experience', allPositions), 2).sent).toEqual(sent.sent);
    const other = read('main', { ...emptyCapture('https://www.linkedin.com/in/sam-other/'), name: 'Sam Other', captured_sections: ['intro'] });
    const merged = mergeProfileRead(sent, other, 3);
    expect(merged.sent).toBeNull();
    expect(merged.capture.experience).toEqual([]);
    expect(merged.capture.name).toBe('Sam Other');
  });

  it('never changes what it was given', () => {
    const first = mergeProfileRead(undefined, fromMain, 1);
    const copy = structuredClone(first);
    mergeProfileRead(first, read('experience', allPositions), 2);
    expect(first).toEqual(copy);
  });
});
