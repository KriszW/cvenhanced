import { useCallback, useMemo } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import type { operations } from '@/shared/api/schema.gen';

export type WorkMode = Schemas['DiscoverWorkMode'];
export type Seniority = Schemas['DiscoverSeniority'];
export type ListingState = Schemas['DiscoverListingState'];
export type MarkFilter = Extract<ListingState, 'saved' | 'applied'>;
export const markFilters: readonly MarkFilter[] = ['saved', 'applied'];

export const workModes: readonly WorkMode[] = ['remote', 'hybrid', 'onsite', 'unknown'];
export const seniorities: readonly Seniority[] = ['intern', 'junior', 'mid', 'senior', 'lead', 'unknown'];
export const windows = [24, 48, 72] as const;
export type Window = (typeof windows)[number];
export const DEFAULT_WINDOW: Window = 72;
export const MAX_TECH = 20;
export const MAX_LANGUAGES = 30;

export interface ListingFilters {
  readonly q: string;
  readonly workMode: WorkMode | null;
  readonly source: string | null;
  readonly tech: readonly string[];
  readonly seniority: Seniority | null;
  readonly country: string | null;
  readonly languages: readonly string[];
  readonly within: Window;
  readonly marks: readonly MarkFilter[];
  readonly showDismissed: boolean;
  readonly onlyNew: boolean;
}

export const noFilters: ListingFilters = {
  q: '',
  workMode: null,
  source: null,
  tech: [],
  seniority: null,
  country: null,
  languages: [],
  within: DEFAULT_WINDOW,
  marks: [],
  showDismissed: false,
  onlyNew: false,
};

const P = {
  q: 'q',
  workMode: 'mode',
  source: 'source',
  tech: 'tech',
  seniority: 'seniority',
  country: 'country',
  languages: 'lang',
  within: 'within',
  marks: 'mark',
  showDismissed: 'dismissed',
  onlyNew: 'new',
} as const;
export const LISTING_PARAM = 'listing';

const isOneOf = <T extends string>(list: readonly T[], value: string | null): value is T =>
  value !== null && (list as readonly string[]).includes(value);

export function filtersFromParams(params: URLSearchParams): ListingFilters {
  const q = (params.get(P.q) ?? '').trim().slice(0, 200);
  const workMode = params.get(P.workMode);
  const source = params.get(P.source);
  const seniority = params.get(P.seniority);
  const country = params.get(P.country);
  const within = Number(params.get(P.within));
  const tech = [...new Set(params.getAll(P.tech).map((t) => t.trim()))]
    .filter((t) => t.length > 0 && t.length <= 50)
    .slice(0, MAX_TECH);
  const languages = [...new Set(params.getAll(P.languages).map((l) => l.trim().toLowerCase()))]
    .filter((l) => /^[a-z]{2}$/.test(l))
    .slice(0, MAX_LANGUAGES);
  return {
    q,
    workMode: isOneOf(workModes, workMode) ? workMode : null,
    source: source !== null && /^[a-z0-9-]{1,40}$/.test(source) ? source : null,
    tech,
    seniority: isOneOf(seniorities, seniority) ? seniority : null,
    country: country !== null && /^[A-Z]{2}$/.test(country) ? country : null,
    languages,
    within: (windows as readonly number[]).includes(within) ? (within as Window) : DEFAULT_WINDOW,
    marks: markFilters.filter((m) => params.getAll(P.marks).includes(m)),
    showDismissed: params.get(P.showDismissed) === '1',
    onlyNew: params.get(P.onlyNew) === '1',
  };
}

export function paramsWithFilters(base: URLSearchParams, filters: ListingFilters): URLSearchParams {
  const next = new URLSearchParams(base);
  for (const name of Object.values(P)) next.delete(name);
  if (filters.q.trim() !== '') next.set(P.q, filters.q.trim());
  if (filters.workMode !== null) next.set(P.workMode, filters.workMode);
  if (filters.source !== null) next.set(P.source, filters.source);
  for (const t of filters.tech) next.append(P.tech, t);
  if (filters.seniority !== null) next.set(P.seniority, filters.seniority);
  if (filters.country !== null) next.set(P.country, filters.country);
  for (const l of filters.languages) next.append(P.languages, l);
  if (filters.within !== DEFAULT_WINDOW) next.set(P.within, String(filters.within));
  for (const m of filters.marks) next.append(P.marks, m);
  if (filters.showDismissed) next.set(P.showDismissed, '1');
  if (filters.onlyNew) next.set(P.onlyNew, '1');
  return next;
}

export function activeFilterCount(filters: ListingFilters): number {
  return (
    (filters.q !== '' ? 1 : 0) +
    (filters.workMode !== null ? 1 : 0) +
    (filters.source !== null ? 1 : 0) +
    filters.tech.length +
    (filters.seniority !== null ? 1 : 0) +
    (filters.country !== null ? 1 : 0) +
    filters.languages.length +
    (filters.within !== DEFAULT_WINDOW ? 1 : 0) +
    filters.marks.length +
    (filters.showDismissed ? 1 : 0) +
    (filters.onlyNew ? 1 : 0)
  );
}

export function apiStates(filters: ListingFilters): ListingState[] | undefined {
  if (filters.marks.length === 0) {
    return filters.showDismissed ? ['none', 'saved', 'applied', 'dismissed'] : undefined;
  }
  return filters.showDismissed ? [...filters.marks, 'dismissed'] : [...filters.marks];
}

export type ListingsQuery = NonNullable<operations['listDiscoverListings']['parameters']['query']>;

export function apiQuery(filters: ListingFilters): ListingsQuery {
  const query: ListingsQuery = { posted_within_hours: filters.within };
  if (filters.q !== '') query.q = filters.q;
  if (filters.workMode !== null) query.work_mode = filters.workMode;
  if (filters.source !== null) query.source = filters.source;
  if (filters.tech.length > 0) query.tech = [...filters.tech];
  if (filters.seniority !== null) query.seniority = filters.seniority;
  if (filters.country !== null) query.country = filters.country;
  if (filters.languages.length > 0) query.allowed_language = [...filters.languages];
  const states = apiStates(filters);
  if (states !== undefined) query.state = states;
  if (filters.onlyNew) query.unseen = true;
  return query;
}

interface OpenedHere {
  readonly openedFromList?: boolean;
}

export const OPENED_FROM_LIST: OpenedHere = { openedFromList: true };

export function useListingsUrl() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const filters = useMemo(() => filtersFromParams(params), [params]);
  const openId = params.get(LISTING_PARAM);

  const setFilters = useCallback(
    (next: ListingFilters) => {
      setParams((current) => {
        const updated = paramsWithFilters(current, next);
        updated.delete(LISTING_PARAM);
        return updated;
      });
    },
    [setParams],
  );

  const detailHref = useCallback(
    (id: string) => {
      const next = new URLSearchParams(params);
      next.set(LISTING_PARAM, id);
      return `?${next.toString()}`;
    },
    [params],
  );

  const openedFromList = (location.state as OpenedHere | null)?.openedFromList === true;
  const closeDetail = useCallback(() => {
    if (openedFromList) {
      void navigate(-1);
      return;
    }
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete(LISTING_PARAM);
        return next;
      },
      { replace: true },
    );
  }, [navigate, openedFromList, setParams]);

  return { filters, setFilters, openId, detailHref, closeDetail };
}
