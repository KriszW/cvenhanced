import { useQuery } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';

export const profileQueryKey = ['candidate', 'profile'] as const;

/** GET /api/v1/profile: the application profile, or its default built from the main CV. */
export function useApplicationProfile() {
  return useQuery({
    queryKey: profileQueryKey,
    queryFn: () => call(api.GET('/api/v1/profile')),
    refetchOnWindowFocus: false,
  });
}
