// Workday career sites: <tenant>.wd<n>.myworkdayjobs.com/…/job/… (rendered by script, so it is
// treated as a single-page app). Labelled facts sit in data-automation-id blocks.
import { absoluteUrl, firstElement, firstText, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, hostIs, type SiteExtractor } from './types';

const FACTS: readonly (readonly [string, string])[] = [
  ['locations', 'location'],
  ['time', 'employment_type'],
  ['postedOn', 'posted'],
  ['requisitionId', 'Job requisition ID'],
  ['remoteType', 'workplace'],
];

function fact(doc: Document, id: string): { label: string; value: string } | null {
  const box = doc.querySelector(`[data-automation-id="${id}"]`);
  if (!box) return null;
  const label = textOf(box.querySelector('dt'), 200);
  const value = [...box.querySelectorAll('dd')].map((dd) => textOf(dd, 300)).filter((v) => v !== '').join('; ');
  return value === '' ? null : { label: label || id, value };
}

export const workday: SiteExtractor = {
  source: 'workday',
  host: hostIs('myworkdayjobs.com', 'myworkdaysite.com'),
  isJobUrl: (url) => /\/job\//i.test(url.pathname),
  spa: true,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['[data-automation-id="jobPostingHeader"]', 'h2[data-automation-id="jobTitle"]']);
    const descriptionRoot = firstElement(doc, ['[data-automation-id="jobPostingDescription"]']);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const extra = [...(draft.extra_info ?? [])];
    let workplaceText = '';
    for (const [id, role] of FACTS) {
      const found = fact(doc, id);
      if (!found) continue;
      if (role === 'location') draft.location = found.value;
      else if (role === 'employment_type') draft.employment_type = found.value;
      else if (role === 'workplace') workplaceText = found.value;
      else extra.push({ label: found.label, value: found.value });
    }
    draft.extra_info = extra;
    const workplace = workplaceFrom(workplaceText, draft.location, title);
    if (workplace !== undefined) draft.workplace_type = workplace;

    const apply = doc.querySelector('a[data-automation-id="adventureButton"][href], a[data-automation-id="applyButton"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
