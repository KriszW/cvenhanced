import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import type { ApplicationProfile } from './model';
import { profileQueryKey } from './queries';

/** PUT /api/v1/profile: the whole profile. */
export function useSaveApplicationProfile() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (profile: ApplicationProfile) => call(api.PUT('/api/v1/profile', { body: profile })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: profileQueryKey }),
  });
}
