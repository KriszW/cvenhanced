import { Button, Menu } from '@mantine/core';
import { IconChevronDown } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { notify } from '@/shared/ui/notify';
import { useChangeStatus } from './mutations';
import type { ListingStatus } from './queries';
import { listingStatuses } from './status';

export interface MoveMenuProps {
  listingId: string;
  title: string;
  status: ListingStatus;
  /** Called with the error when a move fails. */
  onError: (error: unknown) => void;
}

/**
 * Moves a listing to another status from a menu: Enter or Space opens it, the arrow keys choose,
 * Enter moves. There is no drag and drop, so the keyboard and the pointer do the same.
 */
export function MoveMenu({ listingId, title, status, onError }: MoveMenuProps) {
  const { t } = useTranslation('jobs');
  const change = useChangeStatus();
  const targets = listingStatuses.filter((s) => s !== status);
  return (
    // In place (not in a portal) so the open menu stays inside the page's landmarks; no focus
    // placeholder, so opening it with the keyboard focuses the first status.
    <Menu position="bottom-start" withinPortal={false} withInitialFocusPlaceholder={false}>
      <Menu.Target>
        <Button
          size="xs"
          variant="default"
          rightSection={<IconChevronDown size={14} aria-hidden />}
          loading={change.isPending}
          aria-label={t('board.moveLabel', { title })}
        >
          {t('board.move')}
        </Button>
      </Menu.Target>
      <Menu.Dropdown>
        {targets.map((target) => (
          <Menu.Item
            key={target}
            onClick={() => {
              change.mutate(
                { id: listingId, status: target },
                {
                  onSuccess: () => {
                    notify({ message: t('board.moved', { title, status: t(`status.${target}`) }) });
                  },
                  onError,
                },
              );
            }}
          >
            {t('board.moveTo', { status: t(`status.${target}`) })}
          </Menu.Item>
        ))}
      </Menu.Dropdown>
    </Menu>
  );
}
