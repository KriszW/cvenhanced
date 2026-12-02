import { describe, expect, it } from 'vitest';
import { fixtureDoc, parse } from '../../test/helpers';
import { parseProfileCapture, parseProfileRead } from '../shared/profile';
import { readDate, readIssued, readProfile, readRange } from './profile';

const ALEX = 'https://www.linkedin.com/in/alex-example/';

describe('the profile reader', () => {
  it('reads the profile page: the top card, About and the first entries of each section', () => {
    const read = readProfile(fixtureDoc('profile/en/main.html'), ALEX);
    expect(read).not.toBeNull();
    const { capture } = read!;
    expect(read!.page).toBe('main');
    expect(capture.profile_url).toBe(ALEX);
    expect(capture.name).toBe('Alex Example');
    expect(capture.headline).toBe('Backend engineer · Go, PostgreSQL');
    expect(capture.location).toBe('Budapest, Budapest, Hungary');
    expect(capture.about).toBe('I build calm, well-tested services for payments and data.\nMostly in Go, with PostgreSQL underneath.');
    expect(capture.captured_sections).toEqual(['intro', 'about', 'experience', 'education', 'skills', 'certifications', 'languages', 'projects']);
    // Two positions grouped under one company come one by one, each with the company.
    expect(capture.experience).toEqual([
      {
        company: 'Northwind Analytics',
        title: 'Senior Backend Engineer',
        location: 'Budapest, Hungary',
        employment_type: 'Full-time',
        start: '2023-02',
        description_lines: ['• Led the move of the billing service to Go.', '• Cut the nightly batch from 40 to 9 minutes.'],
      },
      {
        company: 'Northwind Analytics',
        title: 'Backend Engineer',
        location: 'Budapest, Hungary',
        employment_type: 'Full-time',
        start: '2020-09',
        end: '2023-01',
        description_lines: ['Built the reporting API.'],
      },
      {
        company: 'Example Payments Kft.',
        title: 'Software Developer',
        location: 'Budapest, Hungary',
        employment_type: 'Full-time',
        start: '2018-03',
        end: '2020-08',
        description_lines: ['- Wrote the card payment gateway.', '- Kept the test suite under five minutes.'],
      },
    ]);
    expect(capture.education).toEqual([
      {
        school: 'Example University of Technology',
        degree: 'Master of Science - MS',
        field: 'Computer Science',
        start: '2014',
        end: '2016',
        grade: 'Excellent',
        description_lines: ['Thesis on streaming joins.'],
      },
    ]);
    expect(capture.skills).toEqual(['Go', 'PostgreSQL']);
    expect(capture.certifications).toEqual([
      { name: 'Example Cloud Architect', issuer: 'Example Cloud', issued: '2022-05', url: 'https://certs.example.com/verify/EX-1234' },
    ]);
    expect(capture.languages).toEqual([
      { language: 'Hungarian', proficiency_text: 'Native or bilingual proficiency' },
      { language: 'English', proficiency_text: 'Full professional proficiency' },
    ]);
    expect(capture.projects).toEqual([
      { name: 'Open data portal', start: '2021-01', end: '2021-06', url: 'https://portal.example.org/', description_lines: ["Published the city's open data as an API."] },
    ]);
    // "Show all" links: those sections hold more than the profile page shows.
    expect(read!.truncated).toEqual(['experience', 'skills']);
    expect(read!.skipped).toEqual({});
    // What the reader gives passes the checker every receiver uses.
    expect(parseProfileRead(read)).toEqual(read);
  });

  it('reads every position of the experience "Show all" page, and only that section', () => {
    const read = readProfile(fixtureDoc('profile/en/details-experience.html'), `${ALEX}details/experience/`);
    expect(read?.page).toBe('experience');
    expect(read?.capture.captured_sections).toEqual(['experience']);
    expect(read?.capture.name).toBeUndefined();
    expect(read?.capture.experience.map((p) => [p.company, p.title, p.start, p.end ?? 'now', p.employment_type ?? ''])).toEqual([
      ['Northwind Analytics', 'Senior Backend Engineer', '2023-02', 'now', 'Full-time'],
      ['Northwind Analytics', 'Backend Engineer', '2020-09', '2023-01', 'Full-time'],
      ['Example Payments Kft.', 'Software Developer', '2018-03', '2020-08', 'Full-time'],
      ['Beispiel Daten GmbH', 'Working Student', '2016-10', '2018-02', 'Part-time'],
      ['Example Coding School', 'Teaching Assistant', '2015', '2016', 'Freelance'],
      ['Riverside Library', 'IT Intern', '2014-06', '2014-09', 'Internship'],
    ]);
    expect(read?.capture.experience[3]?.location).toBe('Munich, Bavaria, Germany');
    expect(parseProfileCapture(read?.capture)).toEqual(read?.capture);
  });

  it('reads the skills "Show all" page', () => {
    const read = readProfile(fixtureDoc('profile/en/details-skills.html'), `${ALEX}details/skills/`);
    expect(read?.capture.skills).toEqual(['Go', 'PostgreSQL', 'Kubernetes', 'gRPC', 'Kafka', 'Python', 'Code review', 'Mentoring']);
  });

  it('reads a page in Hungarian, and counts an entry it cannot read', () => {
    const read = readProfile(fixtureDoc('profile/hu/main.html'), 'https://hu.linkedin.com/in/Minta-Kata/');
    expect(read?.capture.profile_url).toBe('https://www.linkedin.com/in/minta-kata/');
    expect(read?.capture.location).toBe('Szeged, Csongrád-Csanád, Magyarország');
    expect(read?.capture.experience.map((p) => [p.company, p.title, p.start, p.end ?? 'now', p.employment_type ?? '', p.location ?? ''])).toEqual([
      ['Példa Adat Zrt.', 'Vezető adatmérnök', '2022-01', 'now', 'Teljes munkaidős', 'Szeged, Magyarország'],
      ['Példa Adat Zrt.', 'Adatmérnök', '2018-03', '2021-12', 'Részmunkaidős', 'Szeged, Magyarország'],
      ['Mintabank Nyrt.', 'Gyakornok', '2017-06', '2017-09', 'Gyakornoki', 'Budapest, Magyarország'],
    ]);
    expect(read?.skipped).toEqual({ experience: 1 });
    expect(read?.truncated).toEqual(['experience']);
    // One date of a school is when it ended.
    expect(read?.capture.education).toEqual([{ school: 'Minta Tudományegyetem', degree: 'MSc', field: 'Informatika', end: '2016', description_lines: [] }]);
    expect(read?.capture.certifications).toEqual([{ name: 'Minta Adatplatform Szakértő', issuer: 'Minta Akadémia', issued: '2022-05' }]);
    expect(read?.capture.languages).toEqual([
      { language: 'Magyar', proficiency_text: 'Anyanyelvi vagy kétnyelvű szint' },
      { language: 'Angol', proficiency_text: 'Teljes körű szakmai nyelvtudás' },
      { language: 'Német' },
    ]);
  });

  it('reads pages in German, grouped positions included', () => {
    const main = readProfile(fixtureDoc('profile/de/main.html'), 'https://de.linkedin.com/in/max-beispiel/');
    expect(main?.capture.name).toBe('Max Beispiel');
    expect(main?.capture.certifications).toEqual([{ name: 'Beispiel Scrum Master', issuer: 'Beispiel Akademie', issued: '2021-05' }]);
    expect(main?.capture.languages.map((l) => l.proficiency_text)).toEqual(['Muttersprache oder zweisprachig', 'Verhandlungssicher']);
    const details = readProfile(fixtureDoc('profile/de/details-experience.html'), 'https://de.linkedin.com/in/max-beispiel/details/experience/');
    expect(details?.capture.experience.map((p) => [p.company, p.title, p.start, p.end ?? 'now', p.employment_type ?? '', p.location ?? ''])).toEqual([
      ['Beispiel Logistik AG', 'Teamleiter Softwareentwicklung', '2022-03', 'now', 'Vollzeit', 'Hamburg, Deutschland'],
      ['Beispiel Logistik AG', 'Softwareentwickler', '2019-01', '2022-02', 'Vollzeit', 'Hamburg, Deutschland'],
      ['Muster Systeme GmbH', 'Werkstudent', '2016-10', '2018-12', 'Teilzeit', 'Köln, Nordrhein-Westfalen, Deutschland'],
    ]);
    expect(details?.capture.experience[0]?.description_lines).toEqual(['· Führung eines Teams von sechs Personen', '· Einführung von Code-Reviews']);
  });

  it('reads nothing on a page that is not a profile, and never throws', () => {
    const doc = fixtureDoc('profile/en/main.html');
    expect(readProfile(doc, 'https://www.linkedin.com/jobs/view/123/')).toBeNull();
    expect(readProfile(doc, 'https://www.linkedin.com/in/alex-example/recent-activity/')).toBeNull();
    expect(readProfile(doc, 'https://example.com/in/alex-example/')).toBeNull();
    expect(readProfile(doc, 'http://www.linkedin.com/in/alex-example/')).toBeNull();
    expect(readProfile(parse('<html><body><main><h1>Alex</h1></main></body></html>'), ALEX)?.capture.captured_sections).toEqual(['intro']);
    expect(readProfile(parse(''), ALEX)?.capture.captured_sections).toEqual([]);
  });
});

describe('dates on a profile', () => {
  it.each([
    ['Feb 2023 - Present · 1 yr 10 mos', { start: '2023-02', single: false }],
    ['Sep 2020 - Jan 2023 · 2 yrs 5 mos', { start: '2020-09', end: '2023-01', single: false }],
    ['2014 - 2016', { start: '2014', end: '2016', single: false }],
    ['2016', { start: '2016', single: true }],
    ['2022. jan. – jelenleg · 2 év 11 hónap', { start: '2022-01', single: false }],
    ['2018. márc. – 2021. dec.', { start: '2018-03', end: '2021-12', single: false }],
    ['2017. szept. – 2018. máj.', { start: '2017-09', end: '2018-05', single: false }],
    ['März 2022 – Heute · 2 J. 10 Mon.', { start: '2022-03', single: false }],
    ['Okt. 2016–Dez. 2018', { start: '2016-10', end: '2018-12', single: false }],
    ['Mai 2020 – bis heute', { start: '2020-05', single: false }],
  ])('reads %s', (line, want) => {
    expect(readRange(line)).toEqual(want);
  });

  it.each(['Budapest, Hungary', 'Full-time · 4 yrs 4 mos', 'Master of Science - MS, Computer Science', 'Associated with Northwind', 'Spring 2021 - 2022', '2019 - 2020 - 2021'])(
    'does not take %s for dates',
    (line) => {
      expect(readRange(line)).toBeNull();
    },
  );

  it('reads single dates and issue dates', () => {
    expect(readDate('Jänner 2014')).toBe('2014-01');
    expect(readDate('03/2021')).toBe('2021-03');
    expect(readDate('2021 2022')).toBeNull();
    expect(readIssued('Issued May 2022 · Expires May 2025')).toBe('2022-05');
    expect(readIssued('Kiállítva: 2022. máj.')).toBe('2022-05');
    expect(readIssued('Ausgestellt: Mai 2021')).toBe('2021-05');
    expect(readIssued('Example Cloud')).toBeNull();
  });
});
