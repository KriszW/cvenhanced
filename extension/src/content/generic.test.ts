import { describe, expect, it } from 'vitest';
import { fixtureDoc, NOW, parse, summary } from '../../test/helpers';
import { BADGE_THRESHOLD } from '../shared/listing';
import { detectListing, looksLikeJobPage } from './detect';
import { genericSignals, scoreSignals } from './generic';
import { detectLanguage } from './language';

describe('generic detector', () => {
  it('detects a career page without structured data', () => {
    const url = 'https://careers.pinecrest.example/careers/backend-engineer';
    const doc = fixtureDoc('pages/careers/backend-engineer.html');
    expect(looksLikeJobPage(doc, url)).toBe(true);
    const capture = detectListing(doc, url, { mode: 'auto', now: NOW });
    expect(summary(capture)).toMatchObject({
      source: 'generic',
      detection: 'heuristic',
      title: 'Backend Engineer (Go)',
      company: 'Pinecrest Data',
      location: 'Budapest or remote within Hungary',
      apply_url: `${url}#apply`,
      requirements: ['3+ years of professional Go experience.', 'Good knowledge of PostgreSQL.', 'Experience with REST APIs.'],
      nice_to_have: ['Experience with time series databases.'],
      responsibilities: ['Build and maintain our ingestion services in Go.', 'Design database schemas for time series data.', 'Review code and help colleagues grow.'],
      benefits: ['Hybrid work with a quiet office.', 'Learning budget of 1,000 euros a year.'],
      extra_info: [{ label: 'Application deadline', value: '31 December 2026' }],
    });
    expect(capture?.confidence).toBeGreaterThanOrEqual(BADGE_THRESHOLD);
  });

  it('detects a listing given only as JSON-LD (in @graph, with escaped HTML)', () => {
    const url = 'http://localhost:8484/careers/jsonld-only.html';
    const capture = detectListing(fixtureDoc('pages/careers/jsonld-only.html'), url, { mode: 'auto', now: NOW });
    expect(summary(capture)).toMatchObject({
      source: 'generic',
      detection: 'json_ld',
      title: 'QA Engineer',
      company: 'Copperleaf Studio',
      workplace_type: 'remote',
      location: 'Hungary',
      employment_type: 'full_time, contractor',
      salary_text: '900000-1200000 HUF/MONTH',
      responsibilities: ['Write test plans for new exhibits.', 'Automate regression tests.'],
      requirements: ['Two years in software testing.', 'Patience with touch screens.'],
      benefits: ['Free museum entry.'],
      canonical_url: url,
      posted_at: '2026-11-20T08:00:00.000Z',
    });
  });

  it.each([
    ['a news article about hiring', 'pages/news/labour-market.html', 'https://ledger.example/news/labour-market'],
    ['a blog post about interviews', 'pages/blog/first-interview.html', 'https://shed.example/blog/first-interview'],
    ['a product page', 'pages/shop/developer-keyboard.html', 'https://clickwell.example/shop/developer-keyboard'],
    // The page the "Extract with AI" browser test reads: an opening mentioned in running text.
    ['a team news post that mentions an opening', 'pages/news/platform-team.html', 'https://felho.example/news/platform-team'],
  ])('does not detect %s', (_name, path, url) => {
    const doc = fixtureDoc(path);
    expect(detectListing(doc, url, { mode: 'auto', now: NOW })).toBeNull();
    expect(scoreSignals(genericSignals(doc, new URL(url)))).toBeLessThan(BADGE_THRESHOLD);
  });

  it('does not even start on an ordinary page', () => {
    expect(looksLikeJobPage(parse('<h1>Weather today</h1><p>Sunny.</p>'), 'https://weather.example/today')).toBe(false);
    expect(looksLikeJobPage(parse('<h1>Recipe</h1>'), 'chrome://settings')).toBe(false);
  });

  it('"Scan this page" (generic mode) returns what it finds, with the low score as confidence', () => {
    const capture = detectListing(fixtureDoc('pages/news/labour-market.html'), 'https://ledger.example/news/labour-market', { mode: 'generic', now: NOW });
    expect(capture?.detection).toBe('heuristic');
    expect(capture?.title).toBe('Regional hiring slows as manufacturers wait for orders');
    expect(capture?.confidence).toBeLessThan(BADGE_THRESHOLD);
  });

  it('never throws: a broken document or URL gives null', () => {
    expect(detectListing(parse(''), 'not a url', { mode: 'auto' })).toBeNull();
    const doc = document.implementation.createDocument(null, 'feed', null);
    expect(() => detectListing(doc, 'https://feeds.example/jobs.xml', { mode: 'generic' })).not.toThrow();
    expect(looksLikeJobPage(doc, 'https://feeds.example/jobs.xml')).toBe(false);
  });

  it('stays within its time budget on a huge page', () => {
    const items = Array.from({ length: 6_000 }, (_, i) => `<li>Item ${String(i)}</li>`).join('');
    const doc = parse(`<h1>Developer</h1><a href="#">Apply now</a><h2>Requirements</h2><ul>${items}</ul><h2>Benefits</h2><ul><li>x</li></ul>`);
    const started = performance.now();
    const capture = detectListing(doc, 'https://jobs.example/jobs/1', { mode: 'auto', budgetMs: 50 });
    expect(performance.now() - started).toBeLessThan(1_500);
    expect(capture?.requirements.length).toBeLessThanOrEqual(100);
    expect(capture?.description_text.length).toBeLessThanOrEqual(60_000);
  });
});

describe('detectLanguage', () => {
  it('tells English, Hungarian and German apart by stop words', () => {
    expect(detectLanguage('We are looking for a developer who will join our team and work with the product owner and the designers in our office.'.repeat(2), 'de')).toBe('en');
    expect(detectLanguage('Keresünk egy fejlesztőt, aki a csapat munkáját segíti és a termék fejlesztésében is részt vesz, valamint az ügyfelekkel is tartja a kapcsolatot.'.repeat(2), 'en')).toBe('hu');
    expect(detectLanguage('Wir suchen einen Entwickler, der unser Team verstärkt und mit der Produktleitung und den Designern in unserem Büro arbeitet.'.repeat(2), 'en')).toBe('de');
  });

  it('falls back to the page language for short or unknown text', () => {
    expect(detectLanguage('Bonjour', 'fr-FR')).toBe('fr-FR');
    expect(detectLanguage('', 'not a tag!')).toBeUndefined();
  });
});
