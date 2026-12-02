import type { Schemas } from '@/shared/api/client';

// The listing form of "Add listing" and "Edit listing": plain strings while editing, converted to
// the API's shapes on save. Limits mirror the API (ListingCapture's LISTING_LIMITS).

export const limits = {
  description: 60_000,
  field: 1_000,
  item: 2_000,
  items: 100,
  extraInfo: 50,
  label: 200,
  url: 2_048,
  notes: 20_000,
} as const;

export type Workplace = Schemas['ListingWorkplace'];
export const workplaces = ['onsite', 'hybrid', 'remote'] as const satisfies readonly Workplace[];

export interface ListingFormValues {
  url: string;
  title: string;
  company: string;
  location: string;
  employmentType: string;
  workplaceType: Workplace | '';
  salaryText: string;
  language: string;
  applyUrl: string;
  description: string;
  requirements: string;
  niceToHave: string;
  responsibilities: string;
  benefits: string;
  extraInfo: string;
}

export type ListingFormField = keyof ListingFormValues;

/** The form with one field changed (an unknown workplace becomes "not stated"). */
export function setField(v: ListingFormValues, field: ListingFormField, value: string): ListingFormValues {
  if (field === 'workplaceType') return { ...v, workplaceType: workplaces.find((w) => w === value) ?? '' };
  return { ...v, [field]: value };
}

export const emptyForm: ListingFormValues = {
  url: '',
  title: '',
  company: '',
  location: '',
  employmentType: '',
  workplaceType: '',
  salaryText: '',
  language: '',
  applyUrl: '',
  description: '',
  requirements: '',
  niceToHave: '',
  responsibilities: '',
  benefits: '',
  extraInfo: '',
};

/** One item per line; blank lines dropped. */
export function fromLines(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');
}

export function toLines(items: readonly string[]): string {
  return items.join('\n');
}

/** "label: value" per line; a line without a colon is a value without a label and is dropped. */
export function fromExtraInfoLines(text: string): Schemas['ListingExtraInfo'][] {
  return fromLines(text).flatMap((line) => {
    const at = line.indexOf(':');
    if (at <= 0) return [];
    const label = line.slice(0, at).trim();
    const value = line.slice(at + 1).trim();
    return label && value ? [{ label, value }] : [];
  });
}

export function toExtraInfoLines(items: readonly Schemas['ListingExtraInfo'][]): string {
  return items.map((item) => `${item.label}: ${item.value}`).join('\n');
}

export function isHttpUrl(value: string): boolean {
  try {
    const url = new URL(value);
    return (url.protocol === 'http:' || url.protocol === 'https:') && url.username === '' && url.password === '';
  } catch {
    return false;
  }
}

const languageTag = /^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/;

export type FormError =
  | { key: 'required' }
  | { key: 'invalidUrl' }
  | { key: 'invalidLanguage' }
  | { key: 'tooLong'; max: number }
  | { key: 'tooMany'; max: number };

export type FormErrors = Partial<Record<ListingFormField, FormError>>;

/** Checks what the API would refuse, so the owner sees it at the field. */
export function validateListing(v: ListingFormValues, required: readonly ListingFormField[]): FormErrors {
  const errors: FormErrors = {};
  for (const field of required) {
    if (v[field].trim() === '') errors[field] = { key: 'required' };
  }
  for (const field of ['url', 'applyUrl'] as const) {
    const value = v[field].trim();
    if (value !== '' && (!isHttpUrl(value) || value.length > limits.url)) errors[field] = { key: 'invalidUrl' };
  }
  for (const field of ['title', 'company', 'location', 'employmentType', 'salaryText'] as const) {
    if (!errors[field] && v[field].trim().length > limits.field) errors[field] = { key: 'tooLong', max: limits.field };
  }
  if (v.language.trim() !== '' && !languageTag.test(v.language.trim())) errors.language = { key: 'invalidLanguage' };
  if (!errors.description && v.description.length > limits.description) {
    errors.description = { key: 'tooLong', max: limits.description };
  }
  for (const field of ['requirements', 'niceToHave', 'responsibilities', 'benefits'] as const) {
    const items = fromLines(v[field]);
    if (items.length > limits.items) errors[field] = { key: 'tooMany', max: limits.items };
    else if (items.some((item) => item.length > limits.item)) errors[field] = { key: 'tooLong', max: limits.item };
  }
  if (fromExtraInfoLines(v.extraInfo).length > limits.extraInfo) errors.extraInfo = { key: 'tooMany', max: limits.extraInfo };
  return errors;
}

function optional(value: string): string | undefined {
  const text = value.trim();
  return text === '' ? undefined : text;
}

/** The body of createManualListing. */
export function toManualListing(v: ListingFormValues): Schemas['ManualListing'] {
  const body: Schemas['ManualListing'] = {
    title: v.title.trim(),
    company: v.company.trim(),
    description_text: v.description.trim(),
    requirements: fromLines(v.requirements),
    nice_to_have: fromLines(v.niceToHave),
    responsibilities: fromLines(v.responsibilities),
    benefits: fromLines(v.benefits),
    extra_info: fromExtraInfoLines(v.extraInfo),
  };
  const url = optional(v.url);
  if (url) body.url = url;
  const location = optional(v.location);
  if (location) body.location = location;
  const employment = optional(v.employmentType);
  if (employment) body.employment_type = employment;
  if (v.workplaceType) body.workplace_type = v.workplaceType;
  const salary = optional(v.salaryText);
  if (salary) body.salary_text = salary;
  const language = optional(v.language);
  if (language) body.language = language;
  const applyUrl = optional(v.applyUrl);
  if (applyUrl) body.apply_url = applyUrl;
  return body;
}

/** The form for a saved listing. */
export function fromListing(l: Schemas['Listing']): ListingFormValues {
  return {
    url: l.url ?? '',
    title: l.title,
    company: l.company,
    location: l.location,
    employmentType: l.employment_type,
    workplaceType: l.workplace_type ?? '',
    salaryText: l.salary_text,
    language: l.language ?? '',
    applyUrl: l.apply_url ?? '',
    description: l.description_text,
    requirements: toLines(l.requirements),
    niceToHave: toLines(l.nice_to_have),
    responsibilities: toLines(l.responsibilities),
    benefits: toLines(l.benefits),
    extraInfo: toExtraInfoLines(l.extra_info),
  };
}

/** The body of updateListing: every field of the form (the API keeps what did not change). */
export function toUpdate(v: ListingFormValues): Schemas['UpdateListing'] {
  const body: Schemas['UpdateListing'] = {
    title: v.title.trim(),
    company: v.company.trim(),
    location: v.location.trim(),
    employment_type: v.employmentType.trim(),
    workplace_type: v.workplaceType,
    salary_text: v.salaryText.trim(),
    language: v.language.trim(),
    apply_url: v.applyUrl.trim(),
    description_text: v.description.trim(),
    requirements: fromLines(v.requirements),
    nice_to_have: fromLines(v.niceToHave),
    responsibilities: fromLines(v.responsibilities),
    benefits: fromLines(v.benefits),
    extra_info: fromExtraInfoLines(v.extraInfo),
  };
  // An address can be set or changed, never cleared.
  const url = optional(v.url);
  if (url) body.url = url;
  return body;
}

/** Fills the form with what the AI read; the pasted text and the address stay as they are. */
export function withExtraction(v: ListingFormValues, l: Schemas['ExtractedListing']): ListingFormValues {
  return {
    ...v,
    title: l.title ?? v.title,
    company: l.company ?? v.company,
    location: l.location ?? v.location,
    employmentType: l.employment_type ?? v.employmentType,
    workplaceType: l.workplace_type ?? v.workplaceType,
    salaryText: l.salary_text ?? v.salaryText,
    language: l.language ?? v.language,
    requirements: l.requirements.length > 0 ? toLines(l.requirements) : v.requirements,
    niceToHave: l.nice_to_have.length > 0 ? toLines(l.nice_to_have) : v.niceToHave,
    responsibilities: l.responsibilities.length > 0 ? toLines(l.responsibilities) : v.responsibilities,
    benefits: l.benefits.length > 0 ? toLines(l.benefits) : v.benefits,
    extraInfo: l.extra_info.length > 0 ? toExtraInfoLines(l.extra_info) : v.extraInfo,
  };
}
