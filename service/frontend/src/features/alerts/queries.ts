import { infiniteQueryOptions, queryOptions, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type AlertFilter = Schemas['AlertFilter'];
export type AlertFilterUpdate = Schemas['AlertFilterUpdate'];
export type AlertArea = Schemas['AlertArea'];
export type InboxItem = Schemas['AlertInboxItem'];
export type InboxPage = Schemas['AlertInboxPage'];
export type DeliveryStatus = Schemas['AlertDeliveryStatus'];
export type SendResult = Schemas['AlertSendResult'];
export type DeliveryMode = Schemas['AlertDeliveryMode'];

export const alertsKey = ['alerts'] as const;
export const filterKey = [...alertsKey, 'filter'] as const;
export const inboxKey = [...alertsKey, 'inbox'] as const;
export const deliveryKey = [...alertsKey, 'delivery-status'] as const;

export const POLL_MS = 30_000;

/** GET /api/v1/alerts/filter: the alert filter rules, search profile terms, and picker options. */
export function useAlertFilter() {
  return useQuery(
    queryOptions({
      queryKey: filterKey,
      queryFn: () => call(api.GET('/api/v1/alerts/filter')),
    }),
  );
}

/** GET /api/v1/alerts/delivery-status: Discord webhook configuration state, queue counts, last attempt. */
export function useDeliveryStatus() {
  return useQuery(
    queryOptions({
      queryKey: deliveryKey,
      queryFn: () => call(api.GET('/api/v1/alerts/delivery-status')),
      refetchInterval: POLL_MS,
      refetchIntervalInBackground: false,
    }),
  );
}

/** GET /api/v1/alerts/inbox: matched job alert listings, newest first, cursor paged. */
export function inboxQuery() {
  return infiniteQueryOptions({
    queryKey: inboxKey,
    queryFn: ({ pageParam }) =>
      call(api.GET('/api/v1/alerts/inbox', { params: { query: pageParam === null ? {} : { before: pageParam } } })),
    initialPageParam: null as string | null,
    getNextPageParam: (lastPage) => lastPage.next_cursor,
    refetchInterval: POLL_MS,
    refetchIntervalInBackground: false,
  });
}

export function useInbox() {
  return useInfiniteQuery(inboxQuery());
}
