import { useMutation } from '@tanstack/react-query';
import { postLogout } from '../api/client';

/** Signs out via POST /api/auth/logout and navigates to the provider logout URL or home. */
export function useSignOut() {
  return useMutation({
    mutationFn: postLogout,
    onSuccess: (res) => {
      window.location.assign(res.logoutUrl || '/');
    },
  });
}
