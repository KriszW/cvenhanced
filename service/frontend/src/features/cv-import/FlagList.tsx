import { Badge, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { flagTarget } from './model';
import type { ImportFlag } from './queries';

/**
 * What the import left out or wants checked: each flag with its reason, where, and the value. A
 * profile import (no file, no AI) explains itself in its own words.
 */
export function FlagList({ flags, fromProfile = false }: { flags: readonly ImportFlag[]; fromProfile?: boolean }) {
  const { t } = useTranslation('cv-import');
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="import-flags-title">
      <Stack gap="sm">
        <Title order={2} size="h4" id="import-flags-title">
          {t('flags.title')}
        </Title>
        {flags.length === 0 ? (
          <Text size="sm">{t('flags.none')}</Text>
        ) : (
          <>
            <Text size="sm">{fromProfile ? t('flags.introProfile') : t('flags.intro')}</Text>
            <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }}>
              {flags.map((flag, i) => {
                const { section } = flagTarget(flag.path);
                return (
                  <li key={`${flag.path}-${String(i)}`}>
                    <Group gap="xs" wrap="nowrap" align="flex-start">
                      <Badge size="sm" variant="light" color={flag.action === 'dropped' ? 'red' : 'accent'} style={{ flexShrink: 0 }}>
                        {t(`flags.${flag.action}`)}
                      </Badge>
                      <Stack gap={0} style={{ minWidth: 0 }}>
                        <Text size="sm">{t(`flags.codes.${flag.code}`)}</Text>
                        <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>
                          {[t('flags.where', { section: t(`sections.${section}`) }), flag.value ? t('flags.value', { value: flag.value }) : '']
                            .filter(Boolean)
                            .join(' · ')}
                        </Text>
                      </Stack>
                    </Group>
                  </li>
                );
              })}
            </Stack>
          </>
        )}
      </Stack>
    </Paper>
  );
}
