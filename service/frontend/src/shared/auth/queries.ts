import { useQuery } from '@tanstack/react-query';
import { api, call } from '../api/client';

export const meQueryKey = ['identity', 'me'] as const;

/**
 * Who the app acts for (GET /api/v1/me): the owner in local-owner mode or via an OIDC session.
 */
export function useMe(options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: meQueryKey,
    enabled: options?.enabled ?? true,
    queryFn: () => call(api.GET('/api/v1/me')),
    staleTime: 60_000,
  });
}

/** Builds the same-origin OIDC sign-in navigation URL preserving a local return path. */
export function loginUrl(returnTo: string): string {
  const safe = returnTo.startsWith('/') && !returnTo.startsWith('//') && !returnTo.startsWith('/\\') ? returnTo : '/';
  return `/api/auth/login?return_to=${encodeURIComponent(safe)}`;
}
