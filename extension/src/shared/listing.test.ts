import { describe, expect, it } from 'vitest';
import { LISTING_LIMITS, parseListingCapture, type ListingCapture } from './listing';

const valid: ListingCapture = {
  url: 'https://jobs.example/jobs/1',
  source: 'generic',
  detection: 'heuristic',
  title: '  Welder  ',
  description_text: 'Line one\n\n\n\nLine two   with   spaces',
  requirements: ['  Certificate ', ''],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [{ label: 'Deadline', value: '2026-12-01' }],
  confidence: 0.7,
  captured_at: '2026-11-28T10:00:00.000Z',
};

describe('parseListingCapture', () => {
  it('accepts a capture and returns a cleaned copy', () => {
    expect(parseListingCapture(valid)).toEqual({
      ...valid,
      title: 'Welder',
      description_text: 'Line one\n\nLine two with spaces',
      requirements: ['Certificate'],
    });
  });

  it('caps long text and long lists', () => {
    const capture = parseListingCapture({
      ...valid,
      description_text: 'x'.repeat(LISTING_LIMITS.description + 10),
      requirements: Array.from({ length: LISTING_LIMITS.items }, () => 'y'.repeat(LISTING_LIMITS.item + 5)),
    });
    expect(capture?.description_text.length).toBe(LISTING_LIMITS.description);
    expect(capture?.requirements[0]?.length).toBe(LISTING_LIMITS.item);
  });

  it.each([
    ['an unknown key', { ...valid, token: 'x' }],
    ['a javascript: URL', { ...valid, url: 'javascript:alert(1)' }],
    ['a URL with credentials', { ...valid, url: 'https://user:pw@jobs.example/' }],
    ['an apply link that is not http(s)', { ...valid, apply_url: 'data:text/html,hi' }],
    ['an unknown source', { ...valid, source: 'elsewhere' }],
    ['an unknown detection', { ...valid, detection: 'magic' }],
    ['an unknown workplace type', { ...valid, workplace_type: 'moon' }],
    ['a confidence above 1', { ...valid, confidence: 1.5 }],
    ['a confidence that is not a number', { ...valid, confidence: Number.NaN }],
    ['a missing description', { ...valid, description_text: undefined }],
    ['a list that is not strings', { ...valid, requirements: [1] }],
    ['too many items', { ...valid, benefits: Array.from({ length: LISTING_LIMITS.items + 1 }, () => 'b') }],
    ['an extra_info entry with another key', { ...valid, extra_info: [{ label: 'a', value: 'b', html: '<b>' }] }],
    ['a date that does not parse', { ...valid, captured_at: 'yesterday' }],
    ['a bad language tag', { ...valid, language: 'english please' }],
    ['not an object', 'capture'],
    ['null', null],
  ])('refuses %s', (_name, raw) => {
    expect(parseListingCapture(raw)).toBeNull();
  });
});
