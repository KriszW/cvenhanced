// The site extractors of D-13, looked up by hostname.
import { ashby } from './ashby';
import { glassdoor } from './glassdoor';
import { greenhouse } from './greenhouse';
import { indeed } from './indeed';
import { lever } from './lever';
import { linkedin } from './linkedin';
import { personio } from './personio';
import { professionHu } from './profession-hu';
import { smartrecruiters } from './smartrecruiters';
import { stepstone } from './stepstone';
import { teamtailor } from './teamtailor';
import type { SiteExtractor } from './types';
import { workday } from './workday';

export const SITES: readonly SiteExtractor[] = [
  linkedin,
  indeed,
  glassdoor,
  greenhouse,
  lever,
  workday,
  smartrecruiters,
  ashby,
  teamtailor,
  personio,
  stepstone,
  professionHu,
];

export function siteFor(url: URL): SiteExtractor | undefined {
  const hostname = url.hostname.toLowerCase();
  return SITES.find((site) => site.host(hostname));
}

export type { SiteExtractor } from './types';
