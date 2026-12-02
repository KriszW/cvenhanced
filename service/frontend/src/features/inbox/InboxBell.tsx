import { ActionIcon, Indicator } from '@mantine/core';
import { IconBell } from '@tabler/icons-react';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useFormatters } from '@/shared/i18n/format';
import { useUnreadCount } from './queries';

const maxShown = 99;

/**
 * SLOT "shell.header": the bell in the app's header, with the number of unread notifications
 * (asked again every minute and when the tab gets the focus). It opens the inbox.
 */
export default function InboxBell(): JSX.Element {
  const { t } = useTranslation('inbox');
  const { number } = useFormatters();
  const unread = useUnreadCount();
  const count = unread.data?.count ?? 0;
  const label = count > 0 ? t('bell.unread', { count }) : t('bell.label');
  return (
    <Indicator
      disabled={count === 0}
      label={<span aria-hidden>{count > maxShown ? t('bell.overflow') : number(count)}</span>}
      size={18}
      offset={6}
      color="red"
    >
      <ActionIcon component={Link} to="/inbox" variant="default" size="lg" aria-label={label}>
        <IconBell size={18} aria-hidden />
      </ActionIcon>
    </Indicator>
  );
}
