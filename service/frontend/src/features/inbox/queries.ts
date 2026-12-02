import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type InboxNotification = Schemas['InboxNotification'];

/** Every query of the feature starts with this key, so marking read refreshes the list and the bell. */
export const inboxKey = ['inbox'] as const;
export const unreadCountKey = [...inboxKey, 'unread-count'] as const;
export const inboxPageSize = 20;
/** The bell asks again every minute and when the tab gets the focus (there is no push). */
export const unreadPollMs = 60_000;

/** The number on the bell. */
export function useUnreadCount() {
  return useQuery({
    queryKey: unreadCountKey,
    queryFn: () => call(api.GET('/api/v1/inbox/unread-count')),
    refetchInterval: unreadPollMs,
    refetchOnWindowFocus: 'always',
  });
}

/** The owner's notifications, newest first, a page at a time (cursor paging). */
export function useInbox(unreadOnly: boolean) {
  return useInfiniteQuery({
    queryKey: [...inboxKey, 'list', unreadOnly],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/inbox', {
          params: {
            query: {
              limit: inboxPageSize,
              ...(pageParam ? { before: pageParam } : {}),
              ...(unreadOnly ? { unread: true } : {}),
            },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    placeholderData: keepPreviousData,
    refetchOnWindowFocus: 'always',
  });
}
