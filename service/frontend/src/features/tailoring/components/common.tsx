import { Alert, Anchor, Badge, Stack, Text } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import type { TailoringStatus } from '../model';

const statusColor: Record<TailoringStatus, string> = { pending: 'gray', running: 'blue', ready: 'brand', failed: 'red' };

/** A tailoring's (or a letter's) status: its name, coloured from the theme. */
export function StatusBadge({ status }: { status: TailoringStatus }) {
  const { t } = useTranslation('tailoring');
  return (
    <Badge color={statusColor[status]} variant="light" style={{ flexShrink: 0 }}>
      {t(`status.${status}`)}
    </Badge>
  );
}

/**
 * "AI is not set up": not a failure the owner can retry, so it gets its own notice with the way to
 * set it up (the About page explains the key files).
 */
export function AiNotConfiguredNotice() {
  const { t } = useTranslation('tailoring');
  const { t: te } = useTranslation('errors');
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

/** The error of an AI action; "AI is not set up" shows the notice instead. */
export function AiError({ error }: { error: unknown }) {
  if (isApiError(error) && error.statusName === 'AI_NOT_CONFIGURED') {
    return <AiNotConfiguredNotice />;
  }
  return <ErrorDisplay error={error} />;
}
