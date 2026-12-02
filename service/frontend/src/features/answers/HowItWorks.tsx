import { List, Paper, SimpleGrid, Stack, Text, ThemeIcon, Title } from '@mantine/core';
import { IconCheck, IconX } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';

const filled = ['profile', 'cv', 'library', 'ai', 'file'] as const;
const never = ['sensitive', 'consent', 'submit'] as const;

/** A short explanation of what autofill fills, what it never fills, and that it never submits. */
export function HowItWorks() {
  const { t } = useTranslation('answers');
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="answers-how">
      <Title order={2} size="h4" id="answers-how">
        {t('how.title')}
      </Title>
      <Text size="sm" mt="xs" mb="sm">
        {t('how.summary')}
      </Text>
      <SimpleGrid cols={{ base: 1, md: 2 }} spacing="lg">
        <Stack gap="xs">
          <Title order={3} size="h5" id="answers-how-filled">
            {t('how.filled.title')}
          </Title>
          <List
            size="sm"
            spacing="xs"
            aria-labelledby="answers-how-filled"
            icon={
              <ThemeIcon size={20} radius="xl" variant="light" aria-hidden>
                <IconCheck size={14} />
              </ThemeIcon>
            }
          >
            {filled.map((key) => (
              <List.Item key={key}>{t(`how.filled.${key}`)}</List.Item>
            ))}
          </List>
        </Stack>
        <Stack gap="xs">
          <Title order={3} size="h5" id="answers-how-never">
            {t('how.never.title')}
          </Title>
          <List
            size="sm"
            spacing="xs"
            aria-labelledby="answers-how-never"
            icon={
              <ThemeIcon size={20} radius="xl" variant="light" color="red" aria-hidden>
                <IconX size={14} />
              </ThemeIcon>
            }
          >
            {never.map((key) => (
              <List.Item key={key}>{t(`how.never.${key}`)}</List.Item>
            ))}
          </List>
        </Stack>
      </SimpleGrid>
    </Paper>
  );
}
