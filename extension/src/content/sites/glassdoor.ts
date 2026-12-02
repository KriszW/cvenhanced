// Glassdoor job listing (/job-listing/…, /Job/…?jl=, /partner/jobListing.htm): any country domain.
import { firstElement, firstText } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, type SiteExtractor } from './types';

export const glassdoor: SiteExtractor = {
  source: 'glassdoor',
  host: (hostname) => /(^|\.)glassdoor\.(com|[a-z]{2}|co\.[a-z]{2}|com\.[a-z]{2})$/.test(hostname),
  isJobUrl: (url) =>
    /\/job-listing\//i.test(url.pathname) || /jobListing\.htm/i.test(url.pathname) || url.searchParams.has('jl') || url.pathname.includes('/Job/'),
  spa: true,
  extract(doc, _url, deadline) {
    const title = firstText(doc, ['[data-test="job-title"]', '[data-test="jobTitle"]', 'h1[id^="jd-job-title"]']);
    const descriptionRoot = firstElement(doc, [
      '[class*="JobDetails_jobDescription"]',
      '#JobDescriptionContainer',
      '.jobDescriptionContent',
      '[data-test="jobDescriptionContent"]',
    ]);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const company = firstText(doc, ['[data-test="employer-name"]', '[data-test="employerName"]', '[class*="EmployerProfile_employerName"]']).replace(
      /\s*\d(\.\d)?\s*★?$/,
      '',
    );
    if (company !== '') draft.company = company;
    const location = firstText(doc, ['[data-test="location"]', '[data-test="emp-location"]']);
    if (location !== '') draft.location = location;
    const salary = firstText(doc, ['[data-test="detailSalary"]', '[data-test="salaryEstimate"]'], 200);
    if (salary !== '') draft.salary_text = salary;
    const workplace = workplaceFrom(location, title);
    if (workplace !== undefined) draft.workplace_type = workplace;
    return draft;
  },
};
