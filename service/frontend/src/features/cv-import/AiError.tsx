import { Alert, Anchor, Stack, Text } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';

/**
 * The error of an upload. "AI is not set up" is not a failure the owner can retry: it gets its own
 * notice with the way to set it up (the About page explains the key files).
 */
export function AiError({ error }: { error: unknown }) {
  const { t } = useTranslation('cv-import');
  const { t: te } = useTranslation('errors');
  if (isApiError(error) && error.statusName === 'AI_NOT_CONFIGURED') {
    return (
      <Alert color="accent" variant="light" title={t('ai.notConfiguredTitle')} icon={<IconSparkles aria-hidden />}>
        <Stack gap={4}>
          <Text size="sm">{te('status.AI_NOT_CONFIGURED')}</Text>
          <Text size="sm">{t('ai.aboutHint')}</Text>
          <Anchor component={Link} to="/about" size="sm">
            {t('ai.openAbout')}
          </Anchor>
        </Stack>
      </Alert>
    );
  }
  return <ErrorDisplay error={error} />;
}
