import { Button, Group, Stack, Text, TextInput, Title } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { IconPlus, IconSearch } from '@tabler/icons-react';
import { useCallback, useState, type JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { AnswerForm } from './AnswerForm';
import { AnswerList } from './AnswerList';
import { HowItWorks } from './HowItWorks';
import type { Answer } from './queries';

type Editing = { kind: 'new' } | { kind: 'edit'; answer: Answer } | null;

/**
 * The answer library: what autofill does, the saved answers (search, add, edit, remove) and which
 * came from the browser extension.
 */
export default function AnswersPage(): JSX.Element {
  const { t } = useTranslation('answers');
  const [search, setSearch] = useState('');
  const [q] = useDebouncedValue(search.trim(), 300);
  const [editing, setEditing] = useState<Editing>(null);
  const edit = useCallback((answer: Answer) => {
    setEditing({ kind: 'edit', answer });
  }, []);

  return (
    <Stack gap="lg">
      <Group justify="space-between" align="flex-start" wrap="wrap" gap="sm">
        <div>
          <Title order={1}>{t('title')}</Title>
          <Text mt="xs">{t('intro')}</Text>
        </div>
        <Button
          leftSection={<IconPlus size={16} aria-hidden />}
          onClick={() => {
            setEditing({ kind: 'new' });
          }}
        >
          {t('add')}
        </Button>
      </Group>
      <HowItWorks />
      <TextInput
        label={t('search.label')}
        placeholder={t('search.placeholder')}
        leftSection={<IconSearch size={16} aria-hidden />}
        value={search}
        onChange={(event) => {
          setSearch(event.currentTarget.value);
        }}
        type="search"
        maxLength={200}
        style={{ maxWidth: '28rem' }}
      />
      <AnswerList q={q} onEdit={edit} />
      {editing ? (
        <AnswerForm
          key={editing.kind === 'edit' ? editing.answer.id : 'new'}
          answer={editing.kind === 'edit' ? editing.answer : null}
          opened
          onClose={() => {
            setEditing(null);
          }}
        />
      ) : null}
    </Stack>
  );
}
