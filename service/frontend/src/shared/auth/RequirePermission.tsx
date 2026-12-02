import type { ReactNode } from 'react';
import { isApiError } from '../api/errors';
import type { Permission } from '../registry/types';
import { ErrorDisplay } from '../ui/ErrorDisplay';
import { useMe } from './queries';

/**
 * Guards a route by the manifest's permission. With login off the owner is always signed in, so
 * this only shows the error when the backend refuses the identity (401); the backend checks every
 * call again either way.
 */
export function RequirePermission({ permission, children }: { permission: Permission; children: ReactNode }) {
  const me = useMe();
  if (permission === 'public') return children;
  if (me.isError && isApiError(me.error) && me.error.httpStatus === 401) {
    return <ErrorDisplay error={me.error} />;
  }
  return children;
}
