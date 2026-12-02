import type { Schemas } from '@/shared/api/client';
import { isCurrencyCode } from '@/shared/money/money';

export type ApplicationProfile = Schemas['ApplicationProfile'];

export type ProfileProblem = 'required' | 'url' | 'email' | 'country' | 'currency';

function isUrl(value: string): boolean {
  if (/\s/.test(value)) return false;
  try {
    const url = new URL(value);
    return url.protocol === 'http:' || url.protocol === 'https:';
  } catch {
    return false;
  }
}

/** What the backend would refuse, by field path. */
export function profileProblems(p: ApplicationProfile): Record<string, ProfileProblem> {
  const out: Record<string, ProfileProblem> = {};
  const email = p.contact.email.trim();
  if (email && !/^[^@\s]+@[^@\s]+$/.test(email)) out['contact.email'] = 'email';
  const country = (p.contact.address.country_code ?? '').trim();
  if (country && !/^[A-Za-z]{2}$/.test(country)) out['contact.address.country_code'] = 'country';
  for (const key of ['linkedin', 'github', 'portfolio'] as const) {
    const value = (p.links[key] ?? '').trim();
    if (value && !isUrl(value)) out[`links.${key}`] = 'url';
  }
  p.links.other.forEach((l, i) => {
    if (!l.label.trim()) out[`links.other.${String(i)}.label`] = 'required';
    if (!isUrl(l.url.trim())) out[`links.other.${String(i)}.url`] = l.url.trim() ? 'url' : 'required';
  });
  if (p.salary && !isCurrencyCode(p.salary.amount.currency)) out['salary.amount.currency'] = 'currency';
  p.references.forEach((r, i) => {
    if (!r.name.trim()) out[`references.${String(i)}.name`] = 'required';
  });
  return out;
}

function trimOptional(value: string | undefined): string | undefined {
  const v = value?.trim();
  if (!v) return undefined;
  return v;
}

/** The profile as PUT /api/v1/profile gets it: trimmed, empty optional values left out. */
export function profileToWire(p: ApplicationProfile): ApplicationProfile {
  const a = p.contact.address;
  const list = (values: string[]) => values.map((v) => v.trim()).filter(Boolean);
  return {
    contact: {
      given_name: p.contact.given_name.trim(),
      family_name: p.contact.family_name.trim(),
      email: p.contact.email.trim(),
      phone: p.contact.phone.trim(),
      address: {
        street: trimOptional(a.street),
        postal_code: trimOptional(a.postal_code),
        city: trimOptional(a.city),
        region: trimOptional(a.region),
        country_code: trimOptional(a.country_code)?.toUpperCase(),
      },
    },
    links: {
      linkedin: trimOptional(p.links.linkedin),
      github: trimOptional(p.links.github),
      portfolio: trimOptional(p.links.portfolio),
      other: p.links.other.map((l) => ({ label: l.label.trim(), url: l.url.trim() })),
    },
    work_authorisation: {
      authorised_regions: list(p.work_authorisation.authorised_regions),
      needs_sponsorship: p.work_authorisation.needs_sponsorship,
      visa_status: p.work_authorisation.visa_status.trim(),
    },
    salary: p.salary,
    notice_period_days: p.notice_period_days ?? undefined,
    notice_period_text: p.notice_period_text.trim(),
    earliest_start: trimOptional(p.earliest_start),
    relocation: { willing: p.relocation.willing, regions: list(p.relocation.regions) },
    remote_preference: p.remote_preference,
    driving_licence: { has: p.driving_licence.has, categories: list(p.driving_licence.categories) },
    references: p.references.map((r) => ({
      name: r.name.trim(),
      relation: r.relation.trim(),
      contact: r.contact.trim(),
    })),
  };
}
