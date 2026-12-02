import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type Answer = Schemas['Answer'];

/** Every query of the feature starts with this key, so a change refreshes them all. */
export const answersKey = ['autofill', 'answers'] as const;
export const answersPageSize = 20;

/** The saved answers, newest first, a page at a time (cursor paging); `q` searches them. */
export function useAnswers(q: string) {
  return useInfiniteQuery({
    queryKey: [...answersKey, 'list', q],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/autofill/answers', {
          params: {
            query: {
              limit: answersPageSize,
              ...(pageParam ? { before: pageParam } : {}),
              ...(q ? { q } : {}),
            },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    placeholderData: keepPreviousData,
  });
}
