import { Stack, Text, Title } from '@mantine/core';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import { ImportList } from './ImportList';
import { ImportReview } from './ImportReview';
import { UploadForm } from './UploadForm';

/**
 * The import feature is one route (/cv-import); ?import=<id> is one import (reading, review,
 * apply), anything else the upload and the earlier imports.
 */
export default function ImportPage(): JSX.Element {
  const { t } = useTranslation('cv-import');
  const [params] = useSearchParams();
  const id = params.get('import');
  if (id) return <ImportReview key={id} id={id} />;
  return (
    <Stack gap="lg">
      <div>
        <Title order={1}>{t('title')}</Title>
        <Text mt="xs">{t('intro')}</Text>
      </div>
      <UploadForm />
      <ImportList />
    </Stack>
  );
}
