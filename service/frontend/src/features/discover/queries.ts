import { infiniteQueryOptions, queryOptions, skipToken, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { apiQuery, type ListingFilters } from './filters';

export type Listing = Schemas['DiscoverListing'];
export type ListingDetail = Schemas['DiscoverListingDetail'];
export type Source = Schemas['Source'];
export type TrackResult = Schemas['DiscoverTrackResult'];

export const discoverKey = ['discover', 'listings'] as const;

/** GET /api/v1/discover/listings, newest first, cursor paged. */
export function listingsQuery(filters: ListingFilters) {
  return infiniteQueryOptions({
    queryKey: [...discoverKey, 'list', filters],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/discover/listings', {
          params: { query: { ...apiQuery(filters), ...(pageParam === null ? {} : { before: pageParam }) } },
        }),
      ),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.next_cursor,
  });
}

export function useListings(filters: ListingFilters) {
  return useInfiniteQuery(listingsQuery(filters));
}

/** GET /api/v1/discover/listings/{id}: one discovered listing with description. */
export function useListing(id: string | null) {
  return useQuery({
    queryKey: [...discoverKey, 'detail', id],
    queryFn: id === null ? skipToken : () => call(api.GET('/api/v1/discover/listings/{id}', { params: { path: { id } } })),
  });
}

/** GET /api/v1/discover/listings/tech-facets: technologies across recent discovered listings. */
export function useTechFacets(within: number) {
  return useQuery({
    queryKey: [...discoverKey, 'tech-facets', within],
    queryFn: () =>
      call(
        api.GET('/api/v1/discover/listings/tech-facets', {
          params: { query: { posted_within_hours: within } },
        }),
      ),
    select: (data) => data.items,
  });
}

/** GET /api/v1/sources (shares query cache key with SourcesPage without cross-feature imports). */
export const sourcesQuery = queryOptions({
  queryKey: ['sources', 'list'],
  queryFn: () => call(api.GET('/api/v1/sources')),
});

export function useSources() {
  return useQuery({ ...sourcesQuery, select: (data) => data.items });
}
