// Lever postings: jobs(.eu).lever.co/<company>/<posting id>. Sections are explicit: each
// ".section" has an h3 heading and a list.
import { absoluteUrl, firstElement, firstText, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describeParts, hostIs, type SiteExtractor } from './types';

export const lever: SiteExtractor = {
  source: 'lever',
  host: hostIs('lever.co'),
  isJobUrl: (url) => /^\/[^/]+\/[0-9a-f-]{36}\/?$/i.test(url.pathname),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['.posting-headline h2', '.posting-header h2']);
    const content = firstElement(doc, ['.posting-page .content', '.content-wrapper.posting-page', '.section-wrapper.page-full-width']);
    if (title === '' || !content) return null;

    const parts = [...doc.querySelectorAll('[data-qa="job-description"], .posting-page .section:not(.posting-header):not(.last-section-apply), [data-qa="closing-description"]')].map((root) => ({
      root,
    }));
    const draft: ListingDraft = { title, ...describeParts(parts.length > 0 ? parts : [{ root: content }], deadline) };

    const logo = doc.querySelector('.main-header-logo img[alt]');
    const company = (logo?.getAttribute('alt') ?? '').replace(/\s+logo$/i, '').trim() || (/^(.+?) - /.exec(doc.title)?.[1] ?? '').trim();
    if (company !== '') draft.company = company;

    const categories = doc.querySelector('.posting-categories');
    const location = textOf(categories?.querySelector('.location'), 300).replace(/\s*\/\s*$/, '');
    if (location !== '') draft.location = location;
    const commitment = textOf(categories?.querySelector('.commitment'), 200).replace(/\s*\/\s*$/, '');
    if (commitment !== '') draft.employment_type = commitment;
    const workplaceLabel = textOf(categories?.querySelector('.workplaceTypes'), 100);
    const workplace = workplaceFrom(workplaceLabel, location);
    if (workplace !== undefined) draft.workplace_type = workplace;

    const extra = [...(draft.extra_info ?? [])];
    const department = textOf(categories?.querySelector('.department'), 300).replace(/\s*\/\s*$/, '');
    if (department !== '') extra.push({ label: 'Team', value: department });
    draft.extra_info = extra;

    const apply = doc.querySelector('a.postings-btn[href*="/apply"], [data-qa="show-page-apply"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
