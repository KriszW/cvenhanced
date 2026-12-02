// Personio job pages: <company>.jobs.personio.de|com/job/<id>. Descriptions are split into
// titled blocks (often German: "Ihre Aufgaben", "Ihr Profil", "Wir bieten").
import { absoluteUrl, firstText, meta } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describeParts, type SiteExtractor } from './types';

export const personio: SiteExtractor = {
  source: 'personio',
  host: (hostname) => /(^|\.)jobs\.personio\.(de|com)$/.test(hostname),
  isJobUrl: (url) => /\/job\/\d+/.test(url.pathname),
  spa: false,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['[data-test-id="job-title"]', '.job-title h1', 'h1']);
    const blocks = [...doc.querySelectorAll('.job-description-section, [data-test-id="job-description"] > section, .job-description')];
    if (title === '' || blocks.length === 0) return null;

    const draft: ListingDraft = { title, ...describeParts(blocks.map((root) => ({ root })), deadline) };
    const company = meta(doc, 'og:site_name') || (doc.querySelector('header img[alt]')?.getAttribute('alt') ?? '').replace(/\s+logo$/i, '').trim();
    if (company !== '') draft.company = company;

    // "Full-time · Berlin · Hybrid" style subtitle.
    const subtitle = firstText(doc, ['[data-test-id="job-subtitle"]', '.job-subtitle', '.detail-subtitle'], 500);
    const parts = subtitle.split(/\s*[·|•]\s*/).filter((p) => p !== '');
    const employment = parts.find((p) => /full|part|vollzeit|teilzeit|werkstudent|praktikum|intern|teljes|rész/i.test(p));
    if (employment !== undefined) draft.employment_type = employment;
    const workplace = workplaceFrom(subtitle);
    if (workplace !== undefined) draft.workplace_type = workplace;
    const location = parts.find((p) => p !== employment && workplaceFrom(p) === undefined);
    if (location !== undefined) draft.location = location;

    const apply = doc.querySelector('a[href*="#apply"], a[data-test-id="apply-button"][href]');
    const applyUrl = absoluteUrl(apply?.getAttribute('href'), url.href);
    if (applyUrl !== undefined) draft.apply_url = applyUrl;
    return draft;
  },
};
