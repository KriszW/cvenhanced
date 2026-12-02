import { Center, Loader } from '@mantine/core';
import { useTranslation } from 'react-i18next';

/** The one loading indicator of a page or section. */
export function LoadingState() {
  const { t } = useTranslation();
  return (
    <Center py="xl" role="status" aria-label={t('loading')}>
      <Loader size="md" aria-hidden />
    </Center>
  );
}
