import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import { type AlertFilterUpdate, deliveryKey, filterKey, inboxKey } from './queries';

/** PUT /api/v1/alerts/filter: update the alert filter and write the saved filter into cache. */
export function useSaveFilter() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: AlertFilterUpdate) => call(api.PUT('/api/v1/alerts/filter', { body })),
    onSuccess: (data) => {
      client.setQueryData(filterKey, data);
    },
  });
}

/** POST /api/v1/alerts/inbox/read with all: true. */
export function useMarkAllRead() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/alerts/inbox/read', { body: { all: true } })),
    onSuccess: () => client.invalidateQueries({ queryKey: inboxKey }),
  });
}

/** POST /api/v1/alerts/test-message: send a test webhook message to Discord. */
export function useSendTestMessage() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/alerts/test-message')),
    onSuccess: () => client.invalidateQueries({ queryKey: deliveryKey }),
  });
}

/** POST /api/v1/alerts/test-digest: send a test daily digest message to Discord. */
export function useSendTestDigest() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/alerts/test-digest')),
    onSuccess: () => client.invalidateQueries({ queryKey: deliveryKey }),
  });
}
