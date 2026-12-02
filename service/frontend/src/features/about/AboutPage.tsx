import { Alert, Code, Paper, Stack, Table, Title } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import type { JSX, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useInfo } from './queries';

const webAppVersion = import.meta.env.VITE_APP_VERSION ?? 'dev';
const webAppCommit = import.meta.env.VITE_APP_COMMIT ?? 'unknown';

function Facts({ rows }: { rows: readonly (readonly [string, ReactNode])[] }) {
  return (
    <Table variant="vertical" layout="fixed" withTableBorder>
      <Table.Tbody>
        {rows.map(([label, value]) => (
          <Table.Tr key={label}>
            <Table.Th w={{ base: 140, sm: 220 }} scope="row">
              {label}
            </Table.Th>
            <Table.Td style={{ overflowWrap: 'anywhere' }}>{value}</Table.Td>
          </Table.Tr>
        ))}
      </Table.Tbody>
    </Table>
  );
}

export default function AboutPage(): JSX.Element {
  const { t } = useTranslation('about');
  const { t: tc } = useTranslation();
  const info = useInfo();

  let backend: ReactNode;
  if (info.isPending) backend = <LoadingState />;
  else if (info.isError) backend = <ErrorDisplay error={info.error} onRetry={() => void info.refetch()} />;
  else {
    const { ai_configured: aiConfigured, ai_provider: aiProvider } = info.data;
    let ai: string;
    if (!aiConfigured) ai = t('aiNotConfigured');
    else if (aiProvider) ai = t('aiConfiguredWith', { provider: aiProvider });
    else ai = t('aiConfigured');
    backend = (
      <Stack gap="sm">
        <Facts
          rows={[
            [t('version'), <Code key="v">{info.data.version}</Code>],
            [t('commit'), <Code key="c">{info.data.commit}</Code>],
            [t('environment'), <Code key="e">{info.data.env}</Code>],
            [t('signIn'), info.data.login_enabled ? t('signInOn') : t('signInOff')],
            [t('ownerMode'), info.data.owner_mode ? tc('yes') : tc('no')],
            [t('ai'), ai],
          ]}
        />
        {aiConfigured ? null : (
          <Alert variant="light" color="gray" icon={<IconSparkles aria-hidden />}>
            {t('aiHint')}
          </Alert>
        )}
      </Stack>
    );
  }

  return (
    <Stack gap="lg">
      <Title order={1}>{t('title')}</Title>
      <Paper withBorder p="md" component="section" aria-labelledby="about-backend">
        <Title order={2} size="h4" mb="sm" id="about-backend">
          {t('backend')}
        </Title>
        {backend}
      </Paper>
      <Paper withBorder p="md" component="section" aria-labelledby="about-web-app">
        <Title order={2} size="h4" mb="sm" id="about-web-app">
          {t('webApp')}
        </Title>
        <Facts
          rows={[
            [t('version'), <Code key="v">{webAppVersion}</Code>],
            [t('commit'), <Code key="c">{webAppCommit}</Code>],
          ]}
        />
      </Paper>
    </Stack>
  );
}
