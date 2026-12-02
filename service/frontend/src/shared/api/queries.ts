import { useQuery } from '@tanstack/react-query';
import { api, call, setLoginEnabled } from './client';

export const infoQueryKey = ['system', 'info'] as const;

/** Version, commit, environment and sign-in mode of the running backend (GET /api/v1/info, public). */
export function useInfo() {
  return useQuery({
    queryKey: infoQueryKey,
    queryFn: async () => {
      const data = await call(api.GET('/api/v1/info'));
      setLoginEnabled(data.login_enabled);
      return data;
    },
    staleTime: 5 * 60_000,
  });
}
