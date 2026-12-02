import { Alert, Badge, Button, Code, Group, SimpleGrid, Stack, Text } from '@mantine/core';
import { IconListDetails, IconSend } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { SectionCard } from '@/shared/ui/SectionCard';
import { StatTile } from '@/shared/ui/StatTile';
import classes from './AlertsPage.module.css';
import { useResultText } from './format';
import { useSendTestDigest, useSendTestMessage } from './mutations';
import { useDeliveryStatus } from './queries';

function stateColor(good: boolean): string {
  return good ? 'brand' : 'accent';
}

export function DeliveryCard() {
  const { t } = useTranslation('alerts');
  const status = useDeliveryStatus();
  const test = useSendTestMessage();
  const testDigest = useSendTestDigest();
  const resultText = useResultText();
  const f = useFormatters();

  return (
    <SectionCard
      id="delivery-title"
      title={t('delivery.title')}
      badge={
        status.isSuccess ? (
          <Badge data-testid="webhook-state" color={stateColor(status.data.webhook_configured)} variant="dot" size="lg" tt="none">
            {status.data.webhook_configured ? t('delivery.configured') : t('delivery.notConfigured')}
          </Badge>
        ) : null
      }
    >
      <Stack gap="md">
        {status.isPending ? <LoadingState /> : null}
        {status.isError ? <ErrorDisplay error={status.error} onRetry={() => void status.refetch()} /> : null}

        {status.isSuccess ? (
          <>
            {!status.data.webhook_configured ? (
              <Stack gap="xs">
                <Text size="sm">{t('delivery.setupIntro')}</Text>
                <Code block data-testid="webhook-path" className={classes['path']}>
                  {t('delivery.setupPath')}
                </Code>
                <Text size="sm" c="dimmed">
                  {t('delivery.setupAfter')}
                </Text>
              </Stack>
            ) : null}
            <SimpleGrid cols={3} spacing="sm">
              <StatTile label={t('delivery.pending')} value={f.number(status.data.pending)} data-testid="count-pending" color="accent" />
              <StatTile label={t('delivery.sent')} value={f.number(status.data.sent)} data-testid="count-sent" color="brand" />
              <StatTile label={t('delivery.failed')} value={f.number(status.data.failed)} data-testid="count-failed" color="red" />
            </SimpleGrid>
            <Text size="sm" c="dimmed" data-testid="last-attempt">
              {status.data.last_attempt_at !== undefined && status.data.last_result !== undefined
                ? t('delivery.lastAttempt', {
                    time: f.dateTime(status.data.last_attempt_at),
                    result: resultText(status.data.last_result),
                  })
                : t('delivery.noAttempt')}
            </Text>
          </>
        ) : null}

        <Group gap="sm">
          <Button
            variant="default"
            leftSection={<IconSend size={16} aria-hidden />}
            onClick={() => {
              test.mutate();
            }}
            loading={test.isPending}
          >
            {t('delivery.sendTest')}
          </Button>
          <Button
            variant="default"
            leftSection={<IconListDetails size={16} aria-hidden />}
            onClick={() => {
              testDigest.mutate();
            }}
            loading={testDigest.isPending}
          >
            {t('delivery.sendTestDigest')}
          </Button>
        </Group>
        {test.isSuccess ? (
          <Alert role="status" color={stateColor(test.data.result === 'ok')} variant="light" data-testid="test-result">
            {t('delivery.testResult', { result: resultText(test.data.result) })}
          </Alert>
        ) : null}
        {test.isError ? <ErrorDisplay error={test.error} /> : null}
        {testDigest.isSuccess ? (
          <Alert
            role="status"
            color={stateColor(testDigest.data.result === 'ok')}
            variant="light"
            data-testid="test-digest-result"
          >
            {t('delivery.testDigestResult', { result: resultText(testDigest.data.result) })}
          </Alert>
        ) : null}
        {testDigest.isError ? <ErrorDisplay error={testDigest.error} /> : null}
      </Stack>
    </SectionCard>
  );
}
