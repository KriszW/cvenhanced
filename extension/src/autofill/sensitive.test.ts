import { describe, expect, it } from 'vitest';
import type { FormField } from '../shared/autofill';
import { sensitiveCategory } from './sensitive';

const field = (partial: Partial<FormField>): FormField => ({ key: 'k', label: '', type: 'text', required: false, ...partial });
const options = (...labels: string[]) => labels.map((label, i) => ({ value: String(i), label }));

describe("the autofill script's own sensitive check (D-17)", () => {
  it.each([
    ['Gender', 'gender'],
    ['Geschlecht', 'gender'],
    ['Anrede', 'gender'],
    ['Neme', 'gender'],
    ['Pronouns', 'pronouns'],
    ['Date of birth', 'age'],
    ['Születési dátum', 'age'],
    ['Geburtsdatum', 'age'],
    ['Are you Hispanic/Latino?', 'ethnicity'],
    ['Nemzetiség', 'ethnicity'],
    ['Disability Status', 'disability'],
    ['Do you need any accommodation for the interview?', 'disability'],
    ['Veteran Status', 'veteran'],
    ['Sexual orientation', 'sexual_orientation'],
    ['Religion', 'religion'],
    ['Familienstand', 'marital_status'],
    ['Number of children', 'family'],
    ['Do you have any health conditions we should know about?', 'health'],
    ['Have you ever been convicted of a criminal offence?', 'criminal_record'],
    ['Erkölcsi bizonyítvány', 'criminal_record'],
    ['Are you a member of a trade union?', 'union_membership'],
    ['Political affiliation', 'political_opinion'],
  ])('%s → %s', (label, category) => {
    expect(sensitiveCategory(field({ label }))).toBe(category);
  });

  it('reads attributes, autocomplete, the options and a short section heading too', () => {
    expect(sensitiveCategory(field({ name: 'job_application[gender]' }))).toBe('gender');
    expect(sensitiveCategory(field({ autocomplete_attr: 'bday' }))).toBe('age');
    expect(sensitiveCategory(field({ label: 'Please select one', type: 'select', options: options('Male', 'Female') }))).toBe('gender');
    expect(sensitiveCategory(field({ label: 'Pick one', type: 'radio', options: options('Hispanic or Latino', 'Not Hispanic or Latino') }))).toBe('ethnicity');
    expect(sensitiveCategory(field({ label: 'Status', section_heading: 'Veteran status' }))).toBe('veteran');
    expect(sensitiveCategory(field({ label: 'Your answer', section_heading: 'Voluntary Self-Identification' }))).toBe('self_identification');
    expect(sensitiveCategory(field({ label: 'How do you identify?', type: 'select', options: options('A', 'B', 'Prefer not to say') }))).toBe('self_identification');
  });

  it.each([
    'Preferred name',
    'Family name',
    'Racing team experience',
    'Health and safety certificate',
    'Experience in healthcare',
    'European Union work permit',
    'Nationality',
    'Language',
    'Wage expectations',
    'How did you hear about us?',
  ])('leaves "%s" to the plan', (label) => {
    expect(sensitiveCategory(field({ label }))).toBeNull();
  });

  it('does not take a long section heading that only lists its fields for a topic', () => {
    expect(sensitiveCategory(field({ label: 'City', section_heading: 'Personal details: name, address, date of birth and contact' }))).toBeNull();
  });
});
