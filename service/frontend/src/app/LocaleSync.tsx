import { useEffect } from 'react';
import { useInfo } from '@/shared/api/queries';
import { useMe } from '@/shared/auth/queries';
import { applyLocale, ownerLocale } from '@/shared/i18n';

/** Shows the interface in the owner's saved language once the owner is known. */
export function LocaleSync(): null {
  const info = useInfo();
  const me = useMe({ enabled: !info.isPending });
  useEffect(() => {
    if (me.data) void applyLocale(ownerLocale(me.data));
  }, [me.data]);
  return null;
}
