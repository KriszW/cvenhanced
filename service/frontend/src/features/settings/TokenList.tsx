import { Badge, Button, Group, Paper, Stack, Text } from '@mantine/core';
import { IconKey } from '@tabler/icons-react';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { useFormatters } from '@/shared/i18n/format';
import { AppModal } from '@/shared/ui/AppModal';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { useRevokeToken } from './mutations';
import { useTokens } from './queries';

type Token = Schemas['Token'];

function RevokeDialog({ token, onClose }: { token: Token | null; onClose: () => void }) {
  const { t } = useTranslation('settings');
  const { t: tc } = useTranslation();
  const revoke = useRevokeToken();
  const close = () => {
    revoke.reset();
    onClose();
  };
  return (
    <AppModal opened={token !== null} onClose={close} title={t('tokens.revokeTitle')}>
      {token ? (
        <Stack gap="md">
          <Text size="sm">{t('tokens.revokeBody', { name: token.name })}</Text>
          {revoke.isError ? <ErrorDisplay error={revoke.error} /> : null}
          <Group justify="flex-end">
            <Button variant="default" onClick={close}>
              {tc('actions.cancel')}
            </Button>
            <Button
              color="red"
              loading={revoke.isPending}
              onClick={() => {
                revoke.mutate(token.id, {
                  onSuccess: () => {
                    notify({ message: t('tokens.revokeDone') });
                    close();
                  },
                });
              }}
            >
              {t('tokens.revokeConfirm')}
            </Button>
          </Group>
        </Stack>
      ) : null}
    </AppModal>
  );
}

const TokenRow = memo(function TokenRow({ token, onRevoke }: { token: Token; onRevoke: (token: Token) => void }) {
  const { t } = useTranslation('settings');
  const format = useFormatters();
  const revoked = token.revoked_at !== null;
  return (
    <Paper withBorder p="sm" component="li" aria-label={token.name}>
      <Group justify="space-between" align="flex-start" wrap="wrap" gap="sm">
        <Stack gap={4} style={{ minWidth: 0, flex: '1 1 16rem' }}>
          <Group gap="xs" wrap="nowrap">
            <IconKey size={16} aria-hidden />
            <Text fw={600} style={{ overflowWrap: 'anywhere' }}>
              {token.name}
            </Text>
            {revoked ? (
              <Badge color="gray" variant="outline">
                {t('tokens.revoked', { date: format.dateTime(token.revoked_at ?? token.created_at) })}
              </Badge>
            ) : (
              <Badge color="brand" variant="light">
                {t('tokens.active')}
              </Badge>
            )}
          </Group>
          <Group gap="md" wrap="wrap">
            <Text size="sm">{t('tokens.prefix', { prefix: `cve_${token.display_prefix}…` })}</Text>
            <Text size="sm">{t('tokens.created', { date: format.dateTime(token.created_at) })}</Text>
            <Text size="sm">
              {token.last_used_at
                ? t('tokens.lastUsed', { date: format.dateTime(token.last_used_at) })
                : t('tokens.neverUsed')}
            </Text>
          </Group>
        </Stack>
        {revoked ? null : (
          <Button
            variant="light"
            color="red"
            size="xs"
            aria-label={t('tokens.revokeLabel', { name: token.name })}
            onClick={() => {
              onRevoke(token);
            }}
          >
            {t('tokens.revoke')}
          </Button>
        )}
      </Group>
    </Paper>
  );
});

/** The owner's tokens, loaded a page at a time; loaded pages stay when the next one fails. */
export function TokenList() {
  const { t } = useTranslation('settings');
  const { t: tc } = useTranslation();
  const tokens = useTokens();
  const [revoking, setRevoking] = useState<Token | null>(null);

  if (tokens.isPending) return <LoadingState />;
  if (tokens.isError && !tokens.data) {
    return <ErrorDisplay error={tokens.error} onRetry={() => void tokens.refetch()} />;
  }
  const items = tokens.data.pages.flatMap((page) => page.items);

  return (
    <Stack gap="sm">
      {items.length === 0 ? (
        <Text size="sm">{t('tokens.empty')}</Text>
      ) : (
        <Stack component="ul" gap="xs" p={0} m={0} style={{ listStyle: 'none' }} aria-label={t('tokens.list')}>
          {items.map((token) => (
            <TokenRow key={token.id} token={token} onRevoke={setRevoking} />
          ))}
        </Stack>
      )}
      {tokens.isFetchNextPageError ? (
        <ErrorDisplay error={tokens.error} onRetry={() => void tokens.fetchNextPage()} />
      ) : null}
      {tokens.hasNextPage && !tokens.isFetchNextPageError ? (
        <Group>
          <Button variant="default" loading={tokens.isFetchingNextPage} onClick={() => void tokens.fetchNextPage()}>
            {tc('actions.loadMore')}
          </Button>
        </Group>
      ) : null}
      <RevokeDialog
        token={revoking}
        onClose={() => {
          setRevoking(null);
        }}
      />
    </Stack>
  );
}
