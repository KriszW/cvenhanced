import { queryOptions, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type SearchTerm = Schemas['SearchTerm'];
export type SearchTermKind = Schemas['SearchTermKind'];
export type CvSuggestions = Schemas['SearchCvSuggestions'];
export type CvSuggestion = Schemas['SearchCvSuggestion'];

export const searchProfileKey = ['search-profile'] as const;

/** GET /api/v1/search-profile: the search terms in order. */
export const searchProfileQuery = queryOptions({
  queryKey: searchProfileKey,
  queryFn: () => call(api.GET('/api/v1/search-profile')),
});

export function useSearchProfile() {
  return useQuery(searchProfileQuery);
}

/** GET /api/v1/search-profile/main-cv-suggestions: roles and skills derived from the stored Main CV. */
export function useMainCvSuggestions() {
  return useQuery({
    queryKey: [...searchProfileKey, 'main-cv-suggestions'],
    queryFn: () => call(api.GET('/api/v1/search-profile/main-cv-suggestions')),
    enabled: false,
    retry: false,
    gcTime: 0,
  });
}
