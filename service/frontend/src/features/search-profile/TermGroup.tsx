import { ActionIcon, Badge, Group, Stack, Text, Title } from '@mantine/core';
import { IconArrowsExchange, IconX } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import type { SearchTerm, SearchTermKind } from './queries';
import classes from './SearchProfilePage.module.css';

interface TermGroupProps {
  kind: SearchTermKind;
  terms: readonly SearchTerm[];
  onRemove: (index: number) => void;
  onToggle: (index: number) => void;
}

/** The search terms of one kind as chips, with kind switch and remove actions. */
export function TermGroup({ kind, terms, onRemove, onToggle }: TermGroupProps) {
  const { t } = useTranslation('search-profile');
  const title = kind === 'role' ? t('terms.roles') : t('terms.skills');
  const items = terms
    .map((term, index) => ({ term, index, id: term.term + String(index) }))
    .filter((x) => x.term.kind === kind);
  const testId = `terms-${kind}`;
  return (
    <Stack gap="xs" data-testid={testId}>
      <Group gap="xs">
        <Title order={2} size="h4">
          {title}
        </Title>
        <Badge variant="default" size="sm" className={classes['countFigure']} aria-hidden>
          {items.length}
        </Badge>
      </Group>
      {items.length === 0 ? (
        <Text c="dimmed" size="sm">
          {kind === 'role' ? t('terms.rolesEmpty') : t('terms.skillsEmpty')}
        </Text>
      ) : (
        <Group component="ul" gap="xs" className={classes['list']} aria-label={title}>
          {items.map(({ term, index, id }) => (
            <li key={id} className={classes['chip']} data-kind={kind}>
              <Group gap={2} wrap="nowrap">
                <Text size="sm" className={classes['chipText']}>
                  {term.term}
                </Text>
                <ActionIcon
                  variant="subtle"
                  color="gray"
                  size="md"
                  radius="xl"
                  onClick={() => {
                    onToggle(index);
                  }}
                  aria-label={
                    kind === 'role' ? t('terms.toSkill', { term: term.term }) : t('terms.toRole', { term: term.term })
                  }
                >
                  <IconArrowsExchange size={16} aria-hidden />
                </ActionIcon>
                <ActionIcon
                  variant="subtle"
                  color="gray"
                  size="md"
                  radius="xl"
                  onClick={() => {
                    onRemove(index);
                  }}
                  aria-label={t('terms.remove', { term: term.term })}
                >
                  <IconX size={16} aria-hidden />
                </ActionIcon>
              </Group>
            </li>
          ))}
        </Group>
      )}
    </Stack>
  );
}
