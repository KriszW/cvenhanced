import { Alert, Button, Code, Group, Stack, Text } from '@mantine/core';
import { IconAlertTriangle } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '../api/errors';
import { CopyIconButton } from './CopyIconButton';
import { useErrorText } from './errorText';

export interface ErrorDisplayProps {
  error: unknown;
  /** Shows a "try again" button. */
  onRetry?: () => void;
}

/** The one way pages show an error: the text from its status_name, plus the copyable trace id. */
export function ErrorDisplay({ error, onRetry }: ErrorDisplayProps) {
  const { t } = useTranslation();
  const text = useErrorText(error);
  const traceId = isApiError(error) ? error.traceId : null;
  return (
    <Alert color="red" variant="light" title={t('error.title')} icon={<IconAlertTriangle aria-hidden />}>
      <Stack gap="xs">
        <Text size="sm">{text}</Text>
        {traceId ? (
          <Group gap="xs" wrap="nowrap">
            <Text size="xs" component="span">
              {t('error.traceId')}
            </Text>
            <Code style={{ overflowWrap: 'anywhere' }}>{traceId}</Code>
            <CopyIconButton value={traceId} label={t('error.copyTraceId')} copiedLabel={t('error.traceIdCopied')} />
          </Group>
        ) : null}
        {onRetry ? (
          <Group>
            <Button size="xs" variant="light" color="red" onClick={onRetry}>
              {t('actions.retry')}
            </Button>
          </Group>
        ) : null}
      </Stack>
    </Alert>
  );
}
