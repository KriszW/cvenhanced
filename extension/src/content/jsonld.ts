// schema.org JobPosting in JSON-LD: many applicant tracking systems embed it. Parsed defensively:
// broken JSON, @graph, arrays, nested values, HTML (or escaped HTML) in the description.
import { cleanLine, cleanText, LISTING_LIMITS } from '../shared/listing';
import { isoDate, workplaceFrom, type ListingDraft } from './draft';
import { splitSections } from './sections';
import { collectBlocks, elementToText, parseHtml, textToBlocks } from './text';

type Json = null | boolean | number | string | Json[] | JsonObject;
// A recursive type needs an interface here; Record<string, Json> would be circular.
interface JsonObject {
  [key: string]: Json;
}

const MAX_SCRIPTS = 20;
const MAX_NODES = 500;
const MAX_SCRIPT_LENGTH = 500_000;

function isObject(value: Json | undefined): value is JsonObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isJobPosting(node: JsonObject): boolean {
  const type = node['@type'];
  const types = Array.isArray(type) ? type : [type];
  return types.some((t) => typeof t === 'string' && /(^|[/:])JobPosting$/.test(t));
}

function parseJson(text: string): Json | undefined {
  try {
    return JSON.parse(text) as Json;
  } catch {
    // Raw line breaks and tabs inside strings are a common mistake: retry without them.
    try {
      return JSON.parse(text.replace(/[\r\n\t]+/g, ' ')) as Json;
    } catch {
      return undefined;
    }
  }
}

/** Every JobPosting object in the page's JSON-LD (inside @graph, arrays and nested values). */
export function findJobPostings(doc: Document): JsonObject[] {
  const found: JsonObject[] = [];
  let scripts = 0;
  for (const script of doc.querySelectorAll('script')) {
    if ((script.getAttribute('type') ?? '').trim().toLowerCase() !== 'application/ld+json') continue;
    if (++scripts > MAX_SCRIPTS) break;
    const text = script.textContent;
    if (text.length > MAX_SCRIPT_LENGTH || !text.includes('JobPosting')) continue;
    const root = parseJson(text);
    if (root === undefined) continue;
    let nodes = 0;
    const stack: { value: Json; depth: number }[] = [{ value: root, depth: 0 }];
    while (stack.length > 0 && nodes < MAX_NODES) {
      const next = stack.pop();
      if (next === undefined) break;
      nodes++;
      const { value, depth } = next;
      if (depth > 8) continue;
      if (Array.isArray(value)) {
        for (let i = value.length - 1; i >= 0; i--) {
          const item = value[i];
          if (item !== undefined) stack.push({ value: item, depth: depth + 1 });
        }
      } else if (isObject(value)) {
        if (isJobPosting(value)) {
          found.push(value);
          continue;
        }
        for (const child of Object.values(value)) {
          if (typeof child === 'object' && child !== null) stack.push({ value: child, depth: depth + 1 });
        }
      }
    }
  }
  return found;
}

function str(value: Json | undefined): string {
  if (typeof value === 'string') return value;
  if (typeof value === 'number') return String(value);
  return '';
}

function nameOf(value: Json | undefined): string {
  if (Array.isArray(value)) return nameOf(value[0]);
  if (isObject(value)) return str(value.name) || str(value['@value']);
  return str(value);
}

function addressText(value: Json | undefined): string {
  if (typeof value === 'string') return value;
  if (!isObject(value)) return '';
  const country = nameOf(value.addressCountry);
  const parts = [str(value.addressLocality), str(value.addressRegion), country].map((p) => p.trim()).filter((p) => p !== '');
  return [...new Set(parts)].join(', ');
}

function locationText(value: Json | undefined): string {
  const places = Array.isArray(value) ? value : value === undefined ? [] : [value];
  const texts: string[] = [];
  for (const place of places.slice(0, 10)) {
    const text = isObject(place) ? addressText(place.address) || str(place.name) : str(place);
    if (text.trim() !== '' && !texts.includes(text.trim())) texts.push(text.trim());
  }
  return texts.join('; ');
}

function numberText(value: Json | undefined): string {
  if (typeof value === 'number') return String(value);
  if (typeof value === 'string') return value.trim();
  return '';
}

function rangeText(amount: Json | undefined): string {
  if (!isObject(amount)) return numberText(amount);
  const min = numberText(amount.minValue);
  const max = numberText(amount.maxValue);
  return min !== '' && max !== '' ? `${min}-${max}` : numberText(amount.value) || min || max;
}

function salaryText(value: Json | undefined): string {
  if (typeof value === 'string' || typeof value === 'number') return String(value);
  if (!isObject(value)) return '';
  const currency = str(value.currency);
  const range = rangeText(value.value);
  const unit = isObject(value.value) ? str(value.value.unitText) : '';
  return [range, currency].filter((p) => p !== '').join(' ') + (unit !== '' && range !== '' ? `/${unit}` : '');
}

const EMPLOYMENT: Record<string, string> = {
  FULL_TIME: 'full_time',
  PART_TIME: 'part_time',
  CONTRACTOR: 'contractor',
  TEMPORARY: 'temporary',
  INTERN: 'intern',
  VOLUNTEER: 'volunteer',
  PER_DIEM: 'per_diem',
  OTHER: 'other',
};

function employmentText(value: Json | undefined): string {
  const list = Array.isArray(value) ? value : [value];
  const texts = list
    .map((v) => str(v).trim())
    .filter((v) => v !== '')
    .map((v) => EMPLOYMENT[v.toUpperCase().replace(/[\s-]/g, '_')] ?? v);
  return [...new Set(texts)].join(', ');
}

/** Lines of a JSON-LD text property (string, HTML or a list) as items. */
function itemsOf(value: Json | undefined): string[] {
  const list = Array.isArray(value) ? value : value === undefined ? [] : [value];
  const items: string[] = [];
  for (const entry of list.slice(0, LISTING_LIMITS.items)) {
    const text = isObject(entry) ? str(entry.name) || str(entry.description) : str(entry);
    if (text.trim() === '') continue;
    const plain = /<[a-z]/i.test(text) ? elementToText(parseHtml(text).body) : text;
    for (const line of plain.split('\n')) {
      const item = cleanLine(line.replace(/^\s*[-*\u2022]\s+/, ''), LISTING_LIMITS.item);
      if (item !== '' && !items.includes(item)) items.push(item);
    }
  }
  return items;
}

function propertyText(raw: Json | undefined): string {
  if (isObject(raw)) {
    return str(raw.value) || str(raw.name) || str(raw.credentialCategory) || numberText(raw.monthsOfExperience);
  }
  return itemsOf(raw).join('; ');
}

const EXTRA_KEYS = ['validThrough', 'identifier', 'industry', 'occupationalCategory', 'educationRequirements', 'experienceRequirements'] as const;

/** A draft from the richest JobPosting on the page, or null when there is none. */
export function extractJsonLd(doc: Document, deadline = Number.POSITIVE_INFINITY): ListingDraft | null {
  const postings = findJobPostings(doc);
  if (postings.length === 0) return null;
  const job = postings.reduce((best, next) => (str(next.description).length > str(best.description).length ? next : best));

  const draft: ListingDraft = {};
  const title = cleanLine(str(job.title) || str(job.name), LISTING_LIMITS.field);
  if (title !== '') draft.title = title;
  const company = cleanLine(nameOf(job.hiringOrganization), LISTING_LIMITS.field);
  if (company !== '') draft.company = company;

  const remote = str(job.jobLocationType).toUpperCase() === 'TELECOMMUTE';
  let location = locationText(job.jobLocation);
  if (location === '' && remote) location = locationText(job.applicantLocationRequirements);
  if (location !== '') draft.location = cleanLine(location, LISTING_LIMITS.field);
  const employment = employmentText(job.employmentType);
  if (employment !== '') draft.employment_type = employment;
  const workplace = remote ? 'remote' : workplaceFrom(draft.location, draft.title);
  if (workplace !== undefined) draft.workplace_type = workplace;
  const salary = salaryText(job.baseSalary) || salaryText(job.estimatedSalary);
  if (salary !== '') draft.salary_text = cleanLine(salary, LISTING_LIMITS.field);
  const posted = isoDate(job.datePosted);
  if (posted !== undefined) draft.posted_at = posted;
  const language = str(job.inLanguage).trim();
  if (/^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/.test(language)) draft.language = language;

  const description = str(job.description);
  if (description.trim() !== '') {
    const isHtml = /<[a-z!/]/i.test(description) || /&lt;[a-z/]/i.test(description);
    if (isHtml) {
      const body = parseHtml(description).body;
      draft.description_text = elementToText(body);
      Object.assign(draft, splitSections(collectBlocks(body, deadline)));
    } else {
      draft.description_text = cleanText(description, LISTING_LIMITS.description);
      Object.assign(draft, splitSections(textToBlocks(description)));
    }
  }

  // Structured properties some postings carry besides the description.
  const responsibilities = itemsOf(job.responsibilities);
  if (responsibilities.length > (draft.responsibilities?.length ?? 0)) draft.responsibilities = responsibilities;
  const requirements = [...itemsOf(job.qualifications), ...itemsOf(job.skills)];
  if (requirements.length > (draft.requirements?.length ?? 0)) draft.requirements = requirements;
  const benefits = itemsOf(job.jobBenefits);
  if (benefits.length > (draft.benefits?.length ?? 0)) draft.benefits = benefits;

  const extra = [...(draft.extra_info ?? [])];
  for (const key of EXTRA_KEYS) {
    const raw = job[key];
    const value = key === 'validThrough' ? (isoDate(raw) ?? '') : propertyText(raw);
    if (value.trim() !== '') extra.push({ label: key, value: cleanLine(value, LISTING_LIMITS.item) });
  }
  draft.extra_info = extra;
  return draft;
}
