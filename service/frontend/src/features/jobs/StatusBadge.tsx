import { Badge } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import type { ListingStatus } from './queries';
import { statusColor } from './status';

/** A listing's status: its name, coloured from the theme. */
export function StatusBadge({ status }: { status: ListingStatus }) {
  const { t } = useTranslation('jobs');
  return (
    <Badge color={statusColor[status]} variant="light" style={{ flexShrink: 0 }}>
      {t(`status.${status}`)}
    </Badge>
  );
}
