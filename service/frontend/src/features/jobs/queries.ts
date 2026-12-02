import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type ListingStatus = Schemas['ListingStatus'];

/** Every query of the feature starts with this key, so a change refreshes them all. */
export const listingsKey = ['jobs', 'listings'] as const;
export const listingsPageSize = 20;

export interface ListingFilter {
  /** Empty: every status. */
  statuses: readonly ListingStatus[];
  /** Words of the title or company; empty: no search. */
  q: string;
}

/** The owner's listings, newest first, a page at a time (cursor paging). */
export function useListings(filter: ListingFilter) {
  return useInfiniteQuery({
    queryKey: [...listingsKey, 'list', filter.statuses, filter.q],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/jobs/listings', {
          params: {
            query: {
              limit: listingsPageSize,
              ...(pageParam ? { before: pageParam } : {}),
              ...(filter.statuses.length > 0 ? { status: [...filter.statuses] } : {}),
              ...(filter.q.trim() ? { q: filter.q.trim() } : {}),
            },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    placeholderData: keepPreviousData,
  });
}

/** One listing with its sections, notes and status history. */
export function useListing(id: string) {
  return useQuery({
    queryKey: [...listingsKey, 'detail', id],
    queryFn: () => call(api.GET('/api/v1/jobs/listings/{id}', { params: { path: { id } } })),
  });
}
