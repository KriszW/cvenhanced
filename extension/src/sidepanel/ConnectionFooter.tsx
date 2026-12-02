import { Anchor, Badge, Button, Group, Loader, Paper, Stack, Text } from '@mantine/core';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { callWorker, type ConnectionStatus } from '../shared/messages';
import { statusText, usePageEvents } from '../shared/ui/app';

/** The footer: whom the extension is connected as, or why it is not. */
export function ConnectionFooter() {
  const { t } = useTranslation();
  const [status, setStatus] = useState<ConnectionStatus | null>(null);

  const check = useCallback((force: boolean) => {
    callWorker('connection/check', { force })
      .then(setStatus)
      .catch(() => {
        setStatus({ state: 'failed', backendUrl: '', error: 'internal' });
      });
  }, []);

  useEffect(() => {
    check(false);
  }, [check]);

  usePageEvents((event) => {
    if (event.type === 'event/settingsChanged') {
      setStatus(null);
      check(true);
    }
  });

  const openSettings = (
    <Anchor
      component="button"
      type="button"
      size="sm"
      onClick={() => {
        void chrome.runtime.openOptionsPage();
      }}
    >
      {t('panel.connection.openSettings')}
    </Anchor>
  );

  let body;
  if (status === null) {
    body = (
      <Group gap="xs">
        <Loader size="xs" aria-hidden="true" />
        <Text size="sm">{t('panel.connection.checking')}</Text>
      </Group>
    );
  } else if (status.state === 'connected') {
    body = (
      <Badge variant="dot" color="teal" size="lg" tt="none">
        {status.displayName === '' ? t('panel.connection.connectedNoName') : t('panel.connection.connected', { name: status.displayName })}
      </Badge>
    );
  } else if (status.state === 'not_paired') {
    body = (
      <Group gap="xs" justify="space-between">
        <Badge variant="dot" color="gray" size="lg" tt="none">
          {t('panel.connection.notPaired')}
        </Badge>
        {openSettings}
      </Group>
    );
  } else {
    body = (
      <Stack gap={4}>
        <Badge variant="dot" color="red" size="lg" tt="none">
          {t('panel.connection.failed')}
        </Badge>
        <Text size="sm">{status.error === 'api' ? statusText(t, status.statusName) : t(`errors.${status.error}`)}</Text>
        <Group gap="xs">
          <Button
            size="compact-sm"
            variant="default"
            onClick={() => {
              setStatus(null);
              check(true);
            }}
          >
            {t('panel.connection.retry')}
          </Button>
          {openSettings}
        </Group>
      </Stack>
    );
  }

  return (
    <Paper component="footer" p="xs" withBorder data-testid="connection-status" aria-live="polite">
      {body}
    </Paper>
  );
}
