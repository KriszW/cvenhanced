import { Button, Group, Paper, Radio, Stack, Text, TextInput, Title } from '@mantine/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { useMe } from '@/shared/auth/queries';
import { locales, ownerLocale, type Locale } from '@/shared/i18n';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { useUpdateProfile } from './mutations';

const maxNameLength = 100;

function ProfileForm({ me }: { me: Schemas['Me'] }) {
  const { t } = useTranslation('settings');
  const [displayName, setDisplayName] = useState(me.display_name);
  const [locale, setLocale] = useState<Locale>(ownerLocale(me));
  const [nameError, setNameError] = useState<string | null>(null);
  const update = useUpdateProfile();

  const submit = () => {
    const name = displayName.trim();
    if (!name) {
      setNameError(t('profile.displayNameRequired'));
      return;
    }
    setNameError(null);
    update.mutate(
      { display_name: name, locale },
      {
        onSuccess: () => {
          notify({ message: t('profile.saved', { lng: locale }) });
        },
      },
    );
  };

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
      noValidate
    >
      <Stack gap="md">
        <TextInput
          label={t('profile.displayName')}
          description={t('profile.displayNameDescription')}
          value={displayName}
          onChange={(event) => {
            setDisplayName(event.currentTarget.value);
          }}
          maxLength={maxNameLength}
          error={nameError}
          required
          autoComplete="name"
        />
        <Radio.Group
          label={t('profile.language')}
          value={locale}
          onChange={(value) => {
            setLocale(locales.find((l) => l === value) ?? locale);
          }}
        >
          <Group mt="xs">
            {locales.map((l) => (
              <Radio key={l} value={l} label={t(`profile.languages.${l}`)} lang={l} />
            ))}
          </Group>
        </Radio.Group>
        {update.isError ? <ErrorDisplay error={update.error} /> : null}
        <Group>
          <Button type="submit" loading={update.isPending}>
            {t('profile.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

export function ProfileSection() {
  const { t } = useTranslation('settings');
  const me = useMe();
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="settings-profile">
      <Title order={2} size="h3" id="settings-profile">
        {t('profile.title')}
      </Title>
      <Text size="sm" mb="md">
        {t('profile.description')}
      </Text>
      {me.isPending ? <LoadingState /> : null}
      {me.isError ? <ErrorDisplay error={me.error} onRetry={() => void me.refetch()} /> : null}
      {me.isSuccess ? <ProfileForm key={me.data.id} me={me.data} /> : null}
    </Paper>
  );
}
