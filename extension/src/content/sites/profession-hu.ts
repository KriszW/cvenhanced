// profession.hu job ads: www.profession.hu/allas/<slug>-<id>. Hungarian sections ("Feladatok",
// "Elvárások", "Előnyök", "Amit kínálunk") and a block of labelled facts.
import { absoluteUrl, firstElement, firstText, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, hostIs, type SiteExtractor } from './types';

export const professionHu: SiteExtractor = {
  source: 'profession_hu',
  host: hostIs('profession.hu'),
  isJobUrl: (url) => url.pathname.startsWith('/allas/'),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['h1.job-title', '[data-test="job-title"]', '.job-header h1', 'h1']);
    const descriptionRoot = firstElement(doc, ['.job-details', '[data-test="job-description"]', '#job-description']);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const company = firstText(doc, ['.job-header .company-name', '[data-test="company-name"]', '.company-name']);
    if (company !== '') draft.company = company;

    const extra = [...(draft.extra_info ?? [])];
    let workplaceText = '';
    for (const item of doc.querySelectorAll('.job-facts li, [data-test="job-facts"] li')) {
      const label = textOf(item.querySelector('.label, dt, strong'), 200).replace(/[:：]$/, '');
      const valueEl = item.querySelector('.value, dd');
      const value = valueEl ? textOf(valueEl, 500) : textOf(item, 500).replace(label, '').replace(/^[:：\s]+/, '');
      if (label === '' || value === '') continue;
      if (/munkavégzés helye|helyszín/i.test(label)) draft.location = value;
      else if (/foglalkoztatás|munkaidő/i.test(label)) draft.employment_type = value;
      else if (/munkavégzés módja|home office|távmunka/i.test(label)) workplaceText = value;
      else if (/fizetés|bér/i.test(label)) draft.salary_text = value;
      else extra.push({ label, value });
    }
    draft.extra_info = extra;
    const workplace = workplaceFrom(workplaceText, draft.location);
    if (workplace !== undefined) draft.workplace_type = workplace;
    const apply = doc.querySelector('a.apply-button[href], a[data-test="apply-button"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
