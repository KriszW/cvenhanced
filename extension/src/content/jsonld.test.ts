import { describe, expect, it } from 'vitest';
import { parse } from '../../test/helpers';
import { extractJsonLd, findJobPostings } from './jsonld';

// Inside <script>, "</" must be escaped as a real page does, or the HTML parser ends the script.
const page = (...scripts: string[]) =>
  parse(
    `<html><head>${scripts.map((s) => `<script type="application/ld+json">${s.replace(/<\//g, '<\\/')}</script>`).join('')}</head><body></body></html>`,
  );

describe('JSON-LD JobPosting', () => {
  it('reads a plain JobPosting', () => {
    const draft = extractJsonLd(
      page(
        JSON.stringify({
          '@context': 'https://schema.org',
          '@type': 'JobPosting',
          title: 'Welder',
          hiringOrganization: { '@type': 'Organization', name: 'Rivet & Rail Kft.' },
          jobLocation: [
            { '@type': 'Place', address: { addressLocality: 'Győr', addressCountry: { '@type': 'Country', name: 'HU' } } },
            { '@type': 'Place', address: 'Sopron' },
          ],
          employmentType: 'FULL_TIME',
          baseSalary: { '@type': 'MonetaryAmount', currency: 'EUR', value: { '@type': 'QuantitativeValue', value: 2400, unitText: 'MONTH' } },
          datePosted: '2026-11-01',
          validThrough: '2026-12-01T00:00',
          description: '<p>Join us.</p><h4>Requirements</h4><ul><li>Welding certificate</li></ul>',
        }),
      ),
    );
    expect(draft).toMatchObject({
      title: 'Welder',
      company: 'Rivet & Rail Kft.',
      location: 'Győr, HU; Sopron',
      employment_type: 'full_time',
      salary_text: '2400 EUR/MONTH',
      posted_at: '2026-11-01T00:00:00.000Z',
      requirements: ['Welding certificate'],
    });
    expect(draft?.description_text).toBe('Join us.\n\nRequirements\n\n- Welding certificate');
    expect(draft?.extra_info?.find((e) => e.label === 'validThrough')?.value).toMatch(/^2026-1[12]-/);
  });

  it('finds postings inside @graph, arrays and nested values, with @type as a list or a URL', () => {
    const doc = page(
      JSON.stringify({ '@context': 'https://schema.org', '@graph': [{ '@type': 'WebPage' }, { '@type': ['Thing', 'JobPosting'], title: 'A' }] }),
      JSON.stringify([{ '@type': 'http://schema.org/JobPosting', title: 'B' }]),
      JSON.stringify({ '@type': 'ItemPage', mainEntity: { '@type': 'schema:JobPosting', title: 'C' } }),
    );
    expect(findJobPostings(doc).map((p) => p.title)).toEqual(['A', 'B', 'C']);
  });

  it('picks the posting with the longest description', () => {
    const draft = extractJsonLd(
      page(
        JSON.stringify({ '@type': 'JobPosting', title: 'Short', description: 'x' }),
        JSON.stringify({ '@type': 'JobPosting', title: 'Long', description: 'a much longer description' }),
      ),
    );
    expect(draft?.title).toBe('Long');
  });

  it('survives broken JSON: raw line breaks inside strings are repaired, the rest is skipped', () => {
    const doc = page('{ "@type": "JobPosting", "title": "Line\nbreak" }', '{ "@type": "JobPosting", "title": broken', 'not json JobPosting');
    expect(findJobPostings(doc).map((p) => p.title)).toEqual(['Line break']);
  });

  it('reads a remote posting (TELECOMMUTE) and its applicant location', () => {
    const draft = extractJsonLd(
      page(JSON.stringify({ '@type': 'JobPosting', title: 'Writer', jobLocationType: 'TELECOMMUTE', applicantLocationRequirements: { '@type': 'Country', name: 'Germany' } })),
    );
    expect(draft).toMatchObject({ workplace_type: 'remote', location: 'Germany' });
  });

  it('uses structured responsibilities, qualifications and benefits when they are richer', () => {
    const draft = extractJsonLd(
      page(
        JSON.stringify({
          '@type': 'JobPosting',
          title: 'Baker',
          description: 'Bread every morning.',
          responsibilities: '<ul><li>Bake</li><li>Clean</li></ul>',
          qualifications: ['Early riser', 'Food safety course'],
          skills: 'Kneading',
          jobBenefits: 'Free bread\nFree coffee',
        }),
      ),
    );
    expect(draft?.responsibilities).toEqual(['Bake', 'Clean']);
    expect(draft?.requirements).toEqual(['Early riser', 'Food safety course', 'Kneading']);
    expect(draft?.benefits).toEqual(['Free bread', 'Free coffee']);
  });

  it('keeps a plain-text description and splits it', () => {
    const draft = extractJsonLd(page(JSON.stringify({ '@type': 'JobPosting', title: 'Driver', description: 'Intro\nRequirements:\n- Licence C\n- Clean record' })));
    expect(draft?.description_text).toBe('Intro\nRequirements:\n- Licence C\n- Clean record');
    expect(draft?.requirements).toEqual(['Licence C', 'Clean record']);
  });

  it('returns null without a JobPosting, and ignores other types', () => {
    expect(extractJsonLd(page(JSON.stringify({ '@type': 'NewsArticle', headline: 'JobPosting trends' })))).toBeNull();
    expect(extractJsonLd(parse('<p>No scripts</p>'))).toBeNull();
  });

  it('does not run or fetch anything from the description', () => {
    const draft = extractJsonLd(
      page(JSON.stringify({ '@type': 'JobPosting', title: 'Tester', description: '<img src="x" onerror="window.__pwned = true"><script>window.__pwned = true</script><p>Safe</p>' })),
    );
    expect(draft?.description_text).toBe('Safe');
    expect((window as { __pwned?: boolean }).__pwned).toBeUndefined();
  });
});
