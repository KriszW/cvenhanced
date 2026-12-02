import { describe, expect, it } from 'vitest';
import catalogue from '../../../../api/error-catalogue.json';
import errorsEn from '../i18n/locales/en/errors.json';
import errorsHu from '../i18n/locales/hu/errors.json';
import errorsDe from '../i18n/locales/de/errors.json';
import { statusNames } from './statusNames';

const catalogueNames = catalogue.errors.map((e) => e.status_name).sort();

describe('status names', () => {
  it('lists exactly the status names of service/api/error-catalogue.json', () => {
    expect([...statusNames].sort()).toEqual(catalogueNames);
  });

  it.each([
    ['en', errorsEn],
    ['hu', errorsHu],
    ['de', errorsDe],
  ])('has a %s text for every status name and no other', (_locale, messages) => {
    expect(Object.keys(messages.status).sort()).toEqual(catalogueNames);
    for (const text of Object.values(messages.status)) expect(text.trim()).not.toBe('');
  });
});
