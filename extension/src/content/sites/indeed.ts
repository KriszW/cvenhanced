// Indeed job view (/viewjob, or a search page with a selected job): any Indeed country domain.
import { absoluteUrl, firstElement, firstText, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, type SiteExtractor } from './types';

export const indeed: SiteExtractor = {
  source: 'indeed',
  host: (hostname) => /(^|\.)indeed\.(com|[a-z]{2}|co\.[a-z]{2}|com\.[a-z]{2})$/.test(hostname),
  isJobUrl: (url) =>
    /\/(m\/)?viewjob/.test(url.pathname) || url.searchParams.has('vjk') || url.searchParams.has('jk') || url.pathname.includes('/rc/clk'),
  spa: true,
  extract(doc, url, deadline) {
    const rawTitle = firstText(doc, [
      '[data-testid="jobsearch-JobInfoHeader-title"]',
      'h1.jobsearch-JobInfoHeader-title',
      '.jobsearch-JobInfoHeader-title-container h1',
    ]);
    const title = rawTitle.replace(/\s+-\s+(job post|állásajánlat|stellenanzeige)$/i, '').trim();
    const descriptionRoot = firstElement(doc, ['#jobDescriptionText', '.jobsearch-jobDescriptionText']);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const company = firstText(doc, ['[data-testid="inlineHeader-companyName"]', '[data-company-name="true"]', '.jobsearch-CompanyInfoContainer a']);
    if (company !== '') draft.company = company;
    const location = firstText(doc, [
      '[data-testid="inlineHeader-companyLocation"]',
      '[data-testid="job-location"]',
      '[data-testid="jobsearch-JobInfoHeader-companyLocation"]',
    ]);
    if (location !== '') draft.location = location;

    const details = doc.querySelector('#salaryInfoAndJobType');
    const salary = textOf(details?.querySelector('span:first-child'), 200);
    if (/\d/.test(salary)) draft.salary_text = salary;
    const jobType = textOf(details?.querySelector('span:last-child'), 200).replace(/^[-–\s]+/, '');
    if (jobType !== '' && jobType !== salary) draft.employment_type = jobType;

    const workplace = workplaceFrom(location, title);
    if (workplace !== undefined) draft.workplace_type = workplace;
    const apply = doc.querySelector('#applyButtonLinkContainer a[href], a[data-testid="applyButton"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
