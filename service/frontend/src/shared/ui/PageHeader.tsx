import { Group, Text, Title } from '@mantine/core';
import type { ReactNode } from 'react';
import classes from './ui.module.css';

interface PageHeaderProps {
  /** The page's one h1. */
  title: string;
  /** One line under the title saying what the page is for. */
  description?: string;
  /** Page-level actions at the end of the header. */
  actions?: ReactNode;
}

/** The head of a feature page: its h1, a short description, and optional actions. */
export function PageHeader({ title, description, actions }: PageHeaderProps) {
  return (
    <header className={classes['pageHeader']}>
      <div className={classes['pageHeaderText']}>
        <Title order={1}>{title}</Title>
        {description !== undefined ? (
          <Text c="dimmed" size="sm" mt={4}>
            {description}
          </Text>
        ) : null}
      </div>
      {actions !== undefined ? (
        <Group gap="sm" wrap="wrap">
          {actions}
        </Group>
      ) : null}
    </header>
  );
}
