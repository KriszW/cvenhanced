import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';

export const tokensQueryKey = ['identity', 'tokens'] as const;
export const tokensPageSize = 20;
export const reminderSettingsKey = ['jobs', 'reminder-settings'] as const;

/** When the reminders of job listings come (the defaults until the owner saves any). */
export function useReminderSettings() {
  return useQuery({
    queryKey: reminderSettingsKey,
    queryFn: () => call(api.GET('/api/v1/jobs/reminder-settings')),
  });
}

/** The owner's personal access tokens, newest first, a page at a time (cursor paging). */
export function useTokens() {
  return useInfiniteQuery({
    queryKey: tokensQueryKey,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/tokens', {
          params: { query: pageParam ? { limit: tokensPageSize, before: pageParam } : { limit: tokensPageSize } },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
  });
}
