import { Card, Group, Text, Title } from '@mantine/core';
import { type ReactNode, useId } from 'react';
import classes from './ui.module.css';

interface SectionCardProps {
  id?: string;
  title: string;
  badge?: ReactNode;
  actions?: ReactNode;
  description?: string;
  children: ReactNode;
  className?: string;
}

/** A card section with an accessible heading, optional badge, actions, and body. */
export function SectionCard({ id, title, badge, actions, description, children, className }: SectionCardProps) {
  const generatedId = useId();
  const titleId = id ?? generatedId;
  return (
    <Card withBorder component="section" aria-labelledby={titleId} className={className}>
      <div className={classes['sectionHead']}>
        <Group gap="xs" wrap="wrap" className={classes['sectionTitle']}>
          <Title order={2} size="h3" id={titleId}>
            {title}
          </Title>
          {badge}
        </Group>
        {actions !== undefined ? (
          <Group gap="xs" wrap="wrap">
            {actions}
          </Group>
        ) : null}
      </div>
      {description !== undefined ? (
        <Text size="sm" c="dimmed" mt={4}>
          {description}
        </Text>
      ) : null}
      <div className={classes['sectionBody']}>{children}</div>
    </Card>
  );
}
