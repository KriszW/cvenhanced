import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import { inboxKey } from './queries';

function useInvalidateInbox() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: inboxKey });
}

/** POST /api/v1/inbox/{id}/read. */
export function useMarkRead() {
  const invalidate = useInvalidateInbox();
  return useMutation({
    mutationFn: (id: string) => call(api.POST('/api/v1/inbox/{id}/read', { params: { path: { id } } })),
    onSuccess: invalidate,
  });
}

/** POST /api/v1/inbox/read-all. */
export function useMarkAllRead() {
  const invalidate = useInvalidateInbox();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/inbox/read-all')),
    onSuccess: invalidate,
  });
}
