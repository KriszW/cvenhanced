import { ActionIcon, Avatar, Button, FileButton, Group, Paper, SimpleGrid, Stack, Text } from '@mantine/core';
import { IconPhotoUp, IconPlus, IconTrash } from '@tabler/icons-react';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import type { CvDocument, Problems } from '../model';
import { useCvPhotoUrl } from '../queries';
import { TextField } from './fields';

type Basics = Schemas['CvBasics'];

export interface BasicsEditorProps {
  doc: CvDocument;
  onChange: (basics: Basics) => void;
  problems: Problems;
  photo: PhotoFieldProps;
}

/** Name, headline, contact, location and online profiles, and the photo. */
export function BasicsEditor({ doc, onChange, problems, photo }: BasicsEditorProps) {
  const { t } = useTranslation('cv');
  const b = doc.basics;
  const set = (patch: Partial<Basics>) => {
    onChange({ ...b, ...patch });
  };
  const setLocation = (patch: Partial<Basics['location']>) => {
    set({ location: { ...b.location, ...patch } });
  };
  const problem = (path: string) => {
    const p = problems[path];
    return p ? t(`problems.${p}`) : null;
  };
  const nameError = problem('basics.name');
  const emailError = problem('basics.email');
  const countryError = problem('basics.location.country_code');
  const websiteError = problem('basics.website');

  return (
    <Stack gap="sm">
      <PhotoField {...photo} />
      <SimpleGrid cols={{ base: 1, sm: 2 }} spacing="sm" verticalSpacing="xs">
        <TextField
          label={t('fields.name')}
          value={b.name}
          required
          autoComplete="name"
          maxLength={100}
          error={nameError}
          onChange={(name) => {
            set({ name });
          }}
        />
        <TextField
          label={t('fields.headline')}
          description={t('fields.headlineDescription')}
          value={b.headline}
          maxLength={150}
          onChange={(headline) => {
            set({ headline });
          }}
        />
        <TextField
          label={t('fields.email')}
          type="email"
          autoComplete="email"
          value={b.email}
          maxLength={254}
          error={emailError}
          onChange={(email) => {
            set({ email });
          }}
        />
        <TextField
          label={t('fields.phone')}
          type="tel"
          autoComplete="tel"
          value={b.phone}
          maxLength={40}
          onChange={(phone) => {
            set({ phone });
          }}
        />
        <TextField
          label={t('fields.address')}
          autoComplete="street-address"
          value={b.location.address}
          maxLength={200}
          onChange={(address) => {
            setLocation({ address });
          }}
        />
        <TextField
          label={t('fields.postalCode')}
          autoComplete="postal-code"
          value={b.location.postal_code}
          maxLength={20}
          onChange={(postal_code) => {
            setLocation({ postal_code });
          }}
        />
        <TextField
          label={t('fields.city')}
          autoComplete="address-level2"
          value={b.location.city}
          maxLength={100}
          onChange={(city) => {
            setLocation({ city });
          }}
        />
        <TextField
          label={t('fields.region')}
          autoComplete="address-level1"
          value={b.location.region}
          maxLength={100}
          onChange={(region) => {
            setLocation({ region });
          }}
        />
        <TextField
          label={t('fields.countryCode')}
          description={t('fields.countryCodeDescription')}
          autoComplete="country"
          value={b.location.country_code}
          maxLength={2}
          error={countryError}
          onChange={(code) => {
            setLocation({ country_code: code.toUpperCase() });
          }}
        />
        <TextField
          label={t('fields.website')}
          type="url"
          autoComplete="url"
          value={b.website}
          maxLength={300}
          error={websiteError}
          onChange={(website) => {
            set({ website });
          }}
        />
      </SimpleGrid>

      <Text size="sm" fw={500}>
        {t('fields.profiles')}
      </Text>
      {b.profiles.map((profile, index) => (
        <Paper key={index} withBorder p="xs">
          <Group align="flex-end" wrap="wrap" gap="xs">
            <div style={{ flex: '1 1 8rem' }}>
              <TextField
                label={t('fields.network')}
                value={profile.network}
                required
                maxLength={40}
                error={problem(`basics.profiles.${String(index)}.network`)}
                onChange={(network) => {
                  set({ profiles: b.profiles.map((p, i) => (i === index ? { ...p, network } : p)) });
                }}
              />
            </div>
            <div style={{ flex: '2 1 14rem' }}>
              <TextField
                label={t('fields.url')}
                type="url"
                value={profile.url}
                required
                maxLength={300}
                error={problem(`basics.profiles.${String(index)}.url`)}
                onChange={(url) => {
                  set({ profiles: b.profiles.map((p, i) => (i === index ? { ...p, url } : p)) });
                }}
              />
            </div>
            <ActionIcon
              size="lg"
              variant="subtle"
              color="red"
              aria-label={t('actions.removeItem', { item: profile.network || t('fields.network') })}
              onClick={() => {
                set({ profiles: b.profiles.filter((_, i) => i !== index) });
              }}
            >
              <IconTrash size={16} aria-hidden />
            </ActionIcon>
          </Group>
        </Paper>
      ))}
      <Group>
        <Button
          variant="light"
          size="xs"
          leftSection={<IconPlus size={14} aria-hidden />}
          disabled={b.profiles.length >= 10}
          onClick={() => {
            set({ profiles: [...b.profiles, { network: '', url: '' }] });
          }}
        >
          {t('add.profile')}
        </Button>
      </Group>
    </Stack>
  );
}

export interface PhotoFieldProps {
  photoId: string | undefined;
  busy: boolean;
  onUpload: (file: File) => void;
  onRemove: () => void;
}

const photoTypes = 'image/jpeg,image/png,image/webp';

/** The CV photo (D-08): preview, upload (checked for size here, for everything else by the backend), remove. */
export function PhotoField({ photoId, busy, onUpload, onRemove }: PhotoFieldProps) {
  const { t } = useTranslation('cv');
  const url = useCvPhotoUrl(photoId);
  useEffect(() => {
    const objectUrl = url.data;
    return () => {
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [url.data]);

  return (
    <Group align="center" gap="md" wrap="nowrap">
      <Avatar src={photoId ? url.data : null} alt={t('photo.alt')} size={72} radius="md">
        <IconPhotoUp aria-hidden />
      </Avatar>
      <Stack gap={4}>
        <Text size="sm" fw={500}>
          {t('photo.label')}
        </Text>
        <Text size="xs" c="dimmed">
          {t('photo.description')}
        </Text>
        <Group gap="xs">
          <FileButton
            accept={photoTypes}
            onChange={(file) => {
              if (file) onUpload(file);
            }}
          >
            {(props) => (
              <Button {...props} size="xs" variant="light" loading={busy}>
                {photoId ? t('photo.replace') : t('photo.upload')}
              </Button>
            )}
          </FileButton>
          {photoId ? (
            <Button size="xs" variant="subtle" color="red" disabled={busy} onClick={onRemove}>
              {t('photo.remove')}
            </Button>
          ) : null}
        </Group>
      </Stack>
    </Group>
  );
}
