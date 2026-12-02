// SmartRecruiters postings: jobs.smartrecruiters.com/<Company>/<id>-<slug>. The page has one
// element per section (#st-jobDescription, #st-qualifications, #st-additionalInformation).
import { absoluteUrl, firstText, meta, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describeParts, hostIs, type SiteExtractor } from './types';

export const smartrecruiters: SiteExtractor = {
  source: 'smartrecruiters',
  host: hostIs('smartrecruiters.com'),
  isJobUrl: (url) => /^\/[^/]+\/\d{6,}/.test(url.pathname),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['h1.job-title', 'h1[itemprop="title"]']);
    const description = doc.querySelector('#st-jobDescription');
    const qualifications = doc.querySelector('#st-qualifications');
    if (title === '' || (!description && !qualifications)) return null;

    const draft: ListingDraft = {
      title,
      ...describeParts(
        [
          { root: doc.querySelector('#st-companyDescription') },
          { root: description, section: 'responsibilities' },
          { root: qualifications, section: 'requirements' },
          { root: doc.querySelector('#st-additionalInformation') },
        ],
        deadline,
      ),
    };
    const org = doc.querySelector('[itemprop="hiringOrganization"] [itemprop="name"]');
    const company =
      (org?.getAttribute('content') ?? '').trim() ||
      (org ? textOf(org) : '') ||
      (doc.querySelector('.header-logo img[alt]')?.getAttribute('alt') ?? '').trim() ||
      meta(doc, 'og:site_name');
    if (company !== '') draft.company = company;
    const locationEl = doc.querySelector('spl-job-location');
    const location =
      (locationEl?.getAttribute('formattedaddress') ?? '').trim() || firstText(doc, ['[itemprop="jobLocation"]', '.job-details .location']);
    if (location !== '') draft.location = location;
    const employment = firstText(doc, ['[itemprop="employmentType"]'], 200);
    if (employment !== '') draft.employment_type = employment;
    const workplace = workplaceFrom(location, textOf(doc.querySelector('.job-details'), 300));
    if (workplace !== undefined) draft.workplace_type = workplace;
    const apply = doc.querySelector('a.js-oneclick[href], a[data-test="apply-button"][href], #st-apply[href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
