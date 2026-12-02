import { Text } from '@mantine/core';
import type { ReactNode } from 'react';
import classes from './ui.module.css';

interface StatTileProps {
  label: string;
  /** The figure, already formatted. */
  value: ReactNode;
  'data-testid'?: string;
  /** Theme colour name for a small status marker before the label. */
  color?: string;
}

/** One formatted metric with its label and optional theme status dot. */
export function StatTile({ label, value, color, 'data-testid': valueTestId }: StatTileProps) {
  return (
    <div className={classes['stat']}>
      <Text size="xs" c="dimmed" className={classes['statLabel']}>
        {color !== undefined ? (
          <span className={classes['statDot']} style={{ backgroundColor: `var(--mantine-color-${color}-filled)` }} aria-hidden />
        ) : null}
        {label}
      </Text>
      <Text fw={600} size="xl" className={classes['statFigure']} data-testid={valueTestId}>
        {value}
      </Text>
    </div>
  );
}
