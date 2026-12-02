import { Stack, Text, ThemeIcon } from '@mantine/core';
import type { Icon } from '@tabler/icons-react';
import type { ReactNode } from 'react';
import classes from './ui.module.css';

interface EmptyStateProps {
  icon: Icon;
  title: string;
  hint?: string;
  action?: ReactNode;
  compact?: boolean;
}

/** An empty list or section: icon, message, hint, and optional action. */
export function EmptyState({ icon: Glyph, title, hint, action, compact = false }: EmptyStateProps) {
  const iconBox = compact ? 'lg' : 'xl';
  return (
    <Stack align="center" gap="xs" className={compact ? classes['emptyCompact'] : classes['empty']} data-empty-state="">
      <ThemeIcon variant="light" color="gray" size={iconBox} radius="xl" aria-hidden>
        <Glyph size={compact ? 18 : 22} stroke={1.75} aria-hidden />
      </ThemeIcon>
      <Text fw={600} ta="center" className={classes['emptyTitle']}>
        {title}
      </Text>
      {hint !== undefined ? (
        <Text size="sm" c="dimmed" ta="center" className={classes['emptyTitle']}>
          {hint}
        </Text>
      ) : null}
      {action}
    </Stack>
  );
}
