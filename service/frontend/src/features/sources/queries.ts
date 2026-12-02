import { infiniteQueryOptions, queryOptions, skipToken, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type Source = Schemas['Source'];
export type Run = Schemas['Run'];

/** Shared query key root for job board sources (also used by discover). */
export const sourcesKey = ['sources'] as const;

export const RUN_POLL_MS = 5_000;

/** GET /api/v1/sources: every job source with its schedule, last run, and recent listings count. */
export const sourcesQuery = queryOptions({
  queryKey: [...sourcesKey, 'list'],
  queryFn: () => call(api.GET('/api/v1/sources')),
  refetchInterval: (query) => (query.state.data?.items.some((s) => s.run_requested || s.running) === true ? RUN_POLL_MS : false),
});

export function useSources() {
  return useQuery(sourcesQuery);
}

/** GET /api/v1/sources/{key}/runs, cursor-paged newest first. */
export function runsQuery(key: string | null) {
  return infiniteQueryOptions({
    queryKey: [...sourcesKey, 'runs', key],
    queryFn:
      key === null
        ? skipToken
        : ({ pageParam }) =>
            call(
              api.GET('/api/v1/sources/{key}/runs', {
                params: { path: { key }, query: pageParam === null ? {} : { before: pageParam } },
              }),
            ),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.next_cursor,
  });
}

export function useRuns(key: string | null) {
  return useInfiniteQuery(runsQuery(key));
}
