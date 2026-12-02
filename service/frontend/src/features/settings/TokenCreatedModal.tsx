import { Alert, Button, Group, Stack, Text, TextInput } from '@mantine/core';
import { IconAlertTriangle } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { AppModal } from '@/shared/ui/AppModal';
import { CopyIconButton } from '@/shared/ui/CopyIconButton';

export interface TokenCreatedModalProps {
  /** The new token with its secret; null when nothing is shown. */
  created: Schemas['CreatedToken'] | null;
  onClose: () => void;
}

/**
 * Shows a new token's secret once. Closing it drops the secret: the backend keeps only a hash,
 * so it can never be shown again.
 */
export function TokenCreatedModal({ created, onClose }: TokenCreatedModalProps) {
  const { t } = useTranslation('settings');
  return (
    <AppModal
      opened={created !== null}
      onClose={onClose}
      title={t('tokens.createdTitle')}
      size="lg"
      closeOnClickOutside={false}
    >
      {created ? (
        <Stack gap="md">
          <Alert color="accent" variant="light" icon={<IconAlertTriangle aria-hidden />}>
            {t('tokens.createdWarning')}
          </Alert>
          <TextInput
            label={t('tokens.createdTokenLabel', { name: created.name })}
            value={created.token}
            readOnly
            autoComplete="off"
            spellCheck={false}
            onFocus={(event) => {
              event.currentTarget.select();
            }}
            styles={{ input: { fontFamily: 'var(--mantine-font-family-monospace)' } }}
            rightSection={
              <CopyIconButton value={created.token} label={t('tokens.copyToken')} copiedLabel={t('tokens.tokenCopied')} />
            }
          />
          <Text size="sm">{t('extension.addressDescription')}</Text>
          <Group justify="flex-end">
            <Button onClick={onClose}>{t('tokens.done')}</Button>
          </Group>
        </Stack>
      ) : null}
    </AppModal>
  );
}
