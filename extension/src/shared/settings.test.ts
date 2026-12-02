import { describe, expect, it } from 'vitest';
import { hostPermissionFor, languageFromBrowser, normaliseBackendUrl } from './settings';

describe('normaliseBackendUrl', () => {
  it.each([
    ['http://localhost:8480', 'http://localhost:8480'],
    ['  http://localhost:8480/  ', 'http://localhost:8480'],
    ['https://cv.example.org', 'https://cv.example.org'],
    ['HTTP://LOCALHOST:8480', 'http://localhost:8480'],
  ])('%s → %s', (input, expected) => {
    expect(normaliseBackendUrl(input)).toBe(expected);
  });

  it.each(['localhost:8480', 'ftp://localhost', 'http://localhost:8480/api', 'http://u:p@localhost', 'http://localhost/?x=1', 'http://localhost/#x', 'javascript:alert(1)', ''])(
    'refuses %s',
    (input) => {
      expect(normaliseBackendUrl(input)).toBeNull();
    },
  );

  it('asks for exactly the backend origin', () => {
    expect(hostPermissionFor('http://localhost:8480')).toBe('http://localhost:8480/*');
  });
});

describe('languageFromBrowser', () => {
  it('maps the browser language to en or hu', () => {
    expect(languageFromBrowser('hu-HU')).toBe('hu');
    expect(languageFromBrowser('hu')).toBe('hu');
    expect(languageFromBrowser('en-GB')).toBe('en');
    expect(languageFromBrowser('de-DE')).toBe('en');
    expect(languageFromBrowser(undefined)).toBe('en');
  });
});
