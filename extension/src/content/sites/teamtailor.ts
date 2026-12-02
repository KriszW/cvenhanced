// Teamtailor career sites: <company>.teamtailor.com/jobs/<id>-<slug> (also custom domains, which
// the JSON-LD and generic detectors cover).
import { absoluteUrl, firstElement, firstText, meta, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, hostIs, type SiteExtractor } from './types';

export const teamtailor: SiteExtractor = {
  source: 'teamtailor',
  host: hostIs('teamtailor.com'),
  isJobUrl: (url) => /\/jobs\/\d+/.test(url.pathname),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['[data-job-title]', 'main h1', 'h1']);
    const descriptionRoot = firstElement(doc, ['[data-job-body]', '.job-body', 'main .prose', '.prose']);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const company = meta(doc, 'og:site_name') || (doc.querySelector('header img[alt]')?.getAttribute('alt') ?? '').trim();
    if (company !== '') draft.company = company;

    const extra = [...(draft.extra_info ?? [])];
    let workplaceText = '';
    for (const item of doc.querySelectorAll('[data-job-meta] dl > div, dl.job-meta > div')) {
      const label = textOf(item.querySelector('dt'), 200);
      const value = textOf(item.querySelector('dd'), 500);
      if (label === '' || value === '') continue;
      if (/^(location|locations|helyszín|standort)/i.test(label)) draft.location = value;
      else if (/remote|workplace|munkavégzés|arbeitsort/i.test(label)) workplaceText = value;
      else if (/employment|foglalkoztatás|anstellung/i.test(label)) draft.employment_type = value;
      else extra.push({ label, value });
    }
    draft.extra_info = extra;
    const workplace = workplaceFrom(workplaceText, draft.location);
    if (workplace !== undefined) draft.workplace_type = workplace;
    const apply = doc.querySelector('a[href*="/applications/new"], a[data-apply-button][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
