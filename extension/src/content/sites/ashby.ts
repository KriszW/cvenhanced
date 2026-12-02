// Ashby job boards: jobs.ashbyhq.com/<org>/<posting id> (rendered by script). The left pane
// holds labelled facts (Location, Employment Type, Location Type, Department, Compensation).
import { firstElement, firstText, meta, textOf } from '../dom';
import { workplaceFrom, type ListingDraft } from '../draft';
import { describe, hostIs, type SiteExtractor } from './types';

export const ashby: SiteExtractor = {
  source: 'ashby',
  host: hostIs('ashbyhq.com'),
  isJobUrl: (url) => /^\/[^/]+\/[0-9a-f-]{36}/i.test(url.pathname),
  spa: true,
  extract(doc, url, deadline) {
    const title = firstText(doc, ['h1.ashby-job-posting-heading', '[class*="_titles_"] h1', 'main h1']);
    const descriptionRoot = firstElement(doc, ['.ashby-job-posting-description', '[class*="_descriptionText_"]']);
    if (title === '' || !descriptionRoot) return null;

    const draft: ListingDraft = { title, ...describe(descriptionRoot, deadline) };
    const extra = [...(draft.extra_info ?? [])];
    let workplaceText = '';
    for (const section of doc.querySelectorAll('.ashby-job-posting-left-pane [class*="_section_"]')) {
      const heading = section.querySelector('h2');
      const label = textOf(heading, 200);
      const value = textOf(section, 700).slice(label.length).trim();
      if (label === '' || value === '') continue;
      if (/^location$/i.test(label)) draft.location = value;
      else if (/employment type/i.test(label)) draft.employment_type = value;
      else if (/location type|workplace/i.test(label)) workplaceText = value;
      else if (/compensation|salary/i.test(label)) draft.salary_text = value;
      else extra.push({ label, value });
    }
    draft.extra_info = extra;
    const workplace = workplaceFrom(workplaceText, draft.location);
    if (workplace !== undefined) draft.workplace_type = workplace;

    // "<title> @ <company>" or the board's site name.
    const company = (/ @ (.+)$/.exec(doc.title.trim())?.[1] ?? '').trim() || meta(doc, 'og:site_name');
    if (company !== '') draft.company = company;
    draft.apply_url = `${url.origin}${url.pathname.replace(/\/application\/?$/, '').replace(/\/$/, '')}/application`;
    return draft;
  },
};
