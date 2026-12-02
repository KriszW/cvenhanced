// Greenhouse job boards: job-boards(.eu).greenhouse.io/<board>/jobs/<id> (current layout) and
// boards.greenhouse.io/<board>/jobs/<id> (classic layout).
import { firstElement, firstText, meta } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, hostIs, type SiteExtractor } from './types';

function companyFromTitle(doc: Document): string {
  // "Job Application for <title> at <company>"
  const match = / at (.+)$/.exec(doc.title.trim());
  return match?.[1]?.trim() ?? '';
}

export const greenhouse: SiteExtractor = {
  source: 'greenhouse',
  host: hostIs('greenhouse.io'),
  isJobUrl: (url) => /\/jobs\/\d+/.test(url.pathname) || url.searchParams.has('gh_jid'),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['.job__title h1', 'h1.section-header', '.app-title', '#header h1']);
    const descriptionRoot = firstElement(doc, ['.job__description', '#content', '.job-post-content']);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const company =
      firstText(doc, ['.company-name']).replace(/^at\s+/i, '') || meta(doc, 'og:site_name') || companyFromTitle(doc);
    if (company !== '') draft.company = company;
    const location = firstText(doc, ['.job__location', '#header .location', '.location']);
    if (location !== '') draft.location = location;
    const workplace = workplaceFrom(location, title);
    if (workplace !== undefined) draft.workplace_type = workplace;
    if (doc.querySelector('#application, #application_form, form[action*="applications"]')) {
      draft.apply_url = `${url.origin}${url.pathname}#app`;
    }
    return draft;
  },
};
