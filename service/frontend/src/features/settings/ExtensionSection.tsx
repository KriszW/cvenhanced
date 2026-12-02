import { Button, Group, Paper, Stack, Text, TextInput, Title } from '@mantine/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { CopyIconButton } from '@/shared/ui/CopyIconButton';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { useCreateToken } from './mutations';
import { TokenCreatedModal } from './TokenCreatedModal';
import { TokenList } from './TokenList';

const maxNameLength = 100;

function CreateTokenForm() {
  const { t } = useTranslation('settings');
  const [name, setName] = useState('');
  const [nameError, setNameError] = useState<string | null>(null);
  const [created, setCreated] = useState<Schemas['CreatedToken'] | null>(null);
  const create = useCreateToken();

  const submit = () => {
    const trimmed = name.trim();
    if (!trimmed) {
      setNameError(t('tokens.nameRequired'));
      return;
    }
    setNameError(null);
    create.mutate(trimmed, {
      onSuccess: (token) => {
        setName('');
        setCreated(token);
      },
    });
  };

  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
        noValidate
      >
        <Stack gap="sm">
          <Group align="flex-end" gap="sm" wrap="wrap">
            <TextInput
              label={t('tokens.name')}
              description={t('tokens.nameDescription')}
              placeholder={t('tokens.namePlaceholder')}
              value={name}
              onChange={(event) => {
                setName(event.currentTarget.value);
              }}
              maxLength={maxNameLength}
              error={nameError}
              required
              autoComplete="off"
              style={{ flex: '1 1 16rem' }}
            />
            <Button type="submit" loading={create.isPending}>
              {t('tokens.create')}
            </Button>
          </Group>
          {create.isError ? <ErrorDisplay error={create.error} /> : null}
        </Stack>
      </form>
      <TokenCreatedModal
        created={created}
        onClose={() => {
          setCreated(null);
          create.reset();
        }}
      />
    </>
  );
}

export function ExtensionSection() {
  const { t } = useTranslation('settings');
  const address = window.location.origin;
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="settings-extension">
      <Title order={2} size="h3" id="settings-extension">
        {t('extension.title')}
      </Title>
      <Text size="sm" mb="md">
        {t('extension.description')}
      </Text>
      <Stack gap="lg">
        <TextInput
          label={t('extension.address')}
          description={t('extension.addressDescription')}
          value={address}
          readOnly
          rightSection={
            <CopyIconButton value={address} label={t('extension.copyAddress')} copiedLabel={t('extension.addressCopied')} />
          }
        />
        <Stack gap="sm" component="section" aria-labelledby="settings-tokens">
          <Title order={3} size="h4" id="settings-tokens">
            {t('tokens.title')}
          </Title>
          <Text size="sm">{t('tokens.description')}</Text>
          <CreateTokenForm />
          <TokenList />
        </Stack>
      </Stack>
    </Paper>
  );
}
