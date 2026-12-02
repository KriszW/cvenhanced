// StepStone job ads (stepstone.de and its sister domains): /stellenangebote--…. Every part of
// the page carries a data-at marker (header, metadata, one block per section).
import { absoluteUrl, firstText, textOf } from '../dom';
import { isoDate, workplaceFrom, type ListingDraft } from '../draft';
import { describeParts, type SiteExtractor } from './types';

const SECTIONS = [
  ['section-text-introduction-content', undefined],
  ['section-text-description-content', 'responsibilities'],
  ['section-text-profile-content', 'requirements'],
  ['section-text-weoffer-content', 'benefits'],
  ['section-text-additional-content', undefined],
  ['section-text-contact-content', undefined],
] as const;

export const stepstone: SiteExtractor = {
  source: 'stepstone',
  host: (hostname) => /(^|\.)stepstone\.(de|at|be|nl|fr|lu|com)$/.test(hostname),
  isJobUrl: (url) => /stellenangebote--|\/job--|jobs--|\/offres-emploi--/i.test(url.pathname),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['[data-at="header-job-title"]', '[data-at="job-ad-title"]']);
    const parts = SECTIONS.map(([marker, section]) => ({ root: doc.querySelector(`[data-at="${marker}"]`), section }));
    if (title === '' || parts.every((p) => !p.root)) return null;

    const draft: ListingDraft = { title, ...describeParts(parts, deadline) };
    const company = firstText(doc, ['[data-at="metadata-company-name"]', '[data-at="header-company-name"]']);
    if (company !== '') draft.company = company;
    const location = firstText(doc, ['[data-at="metadata-location"]']);
    if (location !== '') draft.location = location;
    const workType = firstText(doc, ['[data-at="metadata-work-type"]'], 200);
    const contract = firstText(doc, ['[data-at="metadata-contract-type"]'], 200);
    const employment = [workType, contract].filter((v) => v !== '').join(', ');
    if (employment !== '') draft.employment_type = employment;
    const salary = firstText(doc, ['[data-at="metadata-salary"]'], 200);
    if (salary !== '') draft.salary_text = salary;
    const workplace = workplaceFrom(firstText(doc, ['[data-at="metadata-work-from-home"]'], 200), workType, location);
    if (workplace !== undefined) draft.workplace_type = workplace;
    const posted = doc.querySelector('[data-at="metadata-online-date"] time[datetime]');
    const postedAt = isoDate(posted?.getAttribute('datetime'));
    if (postedAt !== undefined) draft.posted_at = postedAt;

    const contact = textOf(doc.querySelector('[data-at="section-text-contact-content"]'), 500);
    if (contact !== '') draft.extra_info = [...(draft.extra_info ?? []), { label: 'Kontakt', value: contact }];
    const apply = doc.querySelector('a[data-at="apply-button"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
