import { Badge } from '@mantine/core';
import { IconBuilding, IconHome, IconHomeShare, IconQuestionMark } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import type { WorkMode } from './filters';

const look = {
  remote: { color: 'teal', Icon: IconHome },
  hybrid: { color: 'cyan', Icon: IconHomeShare },
  onsite: { color: 'grape', Icon: IconBuilding },
  unknown: { color: 'gray', Icon: IconQuestionMark },
} as const;

export function WorkModeBadge({ mode }: { mode: WorkMode }) {
  const { t } = useTranslation('discover');
  const { color, Icon } = look[mode];
  return (
    <Badge
      color={color}
      variant="light"
      size="md"
      tt="none"
      fw={600}
      leftSection={<Icon size={13} aria-hidden />}
      data-work-mode={mode}
    >
      {t(`workMode.${mode}`)}
    </Badge>
  );
}
