// LinkedIn job view: the signed-in view (/jobs/view/<id>, or a search/collection with
// currentJobId, which swaps the listing without a page load) and the public guest view.
import { textOf, firstElement, firstText, uniqueTexts, absoluteUrl } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, hostIs, type SiteExtractor } from './types';

const EMPLOYMENT = /\b(full[- ]time|part[- ]time|contract|temporary|internship|volunteer)\b|teljes munkaidő|részmunkaidő|vollzeit|teilzeit/i;

export const linkedin: SiteExtractor = {
  source: 'linkedin',
  host: hostIs('linkedin.com'),
  isJobUrl: (url) => /^\/jobs\/view\/\d+/.test(url.pathname) || (url.pathname.startsWith('/jobs/') && url.searchParams.has('currentJobId')),
  spa: true,
  extract(doc, url, deadline) {
    const title = firstText(doc, [
      '.job-details-jobs-unified-top-card__job-title h1',
      '.job-details-jobs-unified-top-card__job-title',
      '.jobs-unified-top-card__job-title',
      'h1.top-card-layout__title',
      '.topcard__title',
    ]);
    const descriptionRoot = firstElement(doc, [
      '#job-details',
      '.jobs-description__content .jobs-box__html-content',
      '.jobs-description-content__text',
      '.show-more-less-html__markup',
      '.description__text',
    ]);
    if (title === '' || !descriptionRoot) return null;

    const company = firstText(doc, [
      '.job-details-jobs-unified-top-card__company-name a',
      '.job-details-jobs-unified-top-card__company-name',
      '.jobs-unified-top-card__company-name',
      'a.topcard__org-name-link',
      '.topcard__flavor a',
    ]);
    const location = firstText(doc, [
      '.job-details-jobs-unified-top-card__tertiary-description-container .tvm__text',
      '.job-details-jobs-unified-top-card__primary-description-container .tvm__text',
      '.jobs-unified-top-card__bullet',
      '.topcard__flavor--bullet',
    ]);
    const pills = uniqueTexts(
      [...doc.querySelectorAll('.job-details-preferences-and-skills__pill, .job-details-fit-level-preferences button, .jobs-unified-top-card__workplace-type')].map(
        (el) => textOf(el, 100),
      ),
    );

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    if (company !== '') draft.company = company;
    if (location !== '') draft.location = location;

    const extra = [...(draft.extra_info ?? [])];
    // Guest view: "Seniority level", "Employment type", … as label/value items.
    for (const item of doc.querySelectorAll('.description__job-criteria-item')) {
      const label = textOf(item.querySelector('.description__job-criteria-subheader'), 200);
      const value = textOf(item.querySelector('.description__job-criteria-text'), 500);
      if (label === '' || value === '') continue;
      extra.push({ label, value });
      if (/employment type|foglalkoztatás|beschäftigungsart/i.test(label)) draft.employment_type = value;
    }
    draft.extra_info = extra;
    const employment = pills.find((p) => EMPLOYMENT.test(p));
    if (employment !== undefined && draft.employment_type === undefined) draft.employment_type = employment;
    const workplace = workplaceFrom(...pills, location);
    if (workplace !== undefined) draft.workplace_type = workplace;

    const apply = doc.querySelector('a.jobs-apply-button[href], a[data-tracking-control-name*="apply"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
