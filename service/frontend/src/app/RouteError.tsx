import { Button, Group, Stack, Text, Title } from '@mantine/core';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, isRouteErrorResponse, useRouteError } from 'react-router';
import { pageReloader } from '@/shared/registry';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';

export function NotFoundPage(): JSX.Element {
  const { t } = useTranslation();
  return (
    <Stack gap="md">
      <Title order={1}>{t('notFound.title')}</Title>
      <Text>{t('notFound.body')}</Text>
      <Group>
        <Button component={Link} to="/" variant="light">
          {t('notFound.home')}
        </Button>
      </Group>
    </Stack>
  );
}

/** A page that failed to render or to load (also after the one stale-build reload). */
export function RouteError(): JSX.Element {
  const error = useRouteError();
  const { t } = useTranslation();
  if (isRouteErrorResponse(error) && error.status === 404) return <NotFoundPage />;
  return (
    <Stack gap="md">
      <Title order={1}>{t('error.title')}</Title>
      <ErrorDisplay error={error} />
      <Group>
        <Button
          variant="default"
          onClick={() => {
            pageReloader.reload();
          }}
        >
          {t('actions.reload')}
        </Button>
      </Group>
    </Stack>
  );
}
