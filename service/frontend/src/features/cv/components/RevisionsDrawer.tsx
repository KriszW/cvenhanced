import { Button, Drawer, Group, Paper, Stack, Text } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useCvRevisions } from '../queries';

export interface RevisionsDrawerProps {
  opened: boolean;
  onClose: () => void;
  currentRevision: number;
  onRestore: (id: string, revision: number) => void;
  restoring: string | null;
  restoreError: unknown;
}

/** Earlier versions of the main CV, newest first, with restore. */
export function RevisionsDrawer({
  opened,
  onClose,
  currentRevision,
  onRestore,
  restoring,
  restoreError,
}: RevisionsDrawerProps) {
  const { t } = useTranslation('cv');
  const { t: tc } = useTranslation();
  const { dateTime } = useFormatters();
  const revisions = useCvRevisions(opened);
  const items = revisions.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    // Composed like AppModal: the drawer's header is not a page banner (the shell's header is the only one).
    <Drawer.Root opened={opened} onClose={onClose} position="right">
      <Drawer.Overlay />
      <Drawer.Content>
        <Drawer.Header role="none">
          <Drawer.Title>{t('revisions.title')}</Drawer.Title>
          <Drawer.CloseButton aria-label={tc('actions.close')} />
        </Drawer.Header>
        <Drawer.Body>
          <Stack gap="sm">
            <Text size="sm">{t('revisions.intro')}</Text>
            {currentRevision > 0 ? (
              <Text size="sm" fw={600}>
                {t('revisions.current', { revision: currentRevision })}
              </Text>
            ) : null}
            {restoreError ? <ErrorDisplay error={restoreError} /> : null}
            {revisions.isPending ? <LoadingState /> : null}
            {revisions.isError && items.length === 0 ? (
              <ErrorDisplay error={revisions.error} onRetry={() => void revisions.refetch()} />
            ) : null}
            {revisions.isSuccess && items.length === 0 ? <Text size="sm">{t('revisions.empty')}</Text> : null}
            {items.map((r) => (
              <Paper
                key={r.id}
                withBorder
                p="sm"
                component="article"
                aria-label={t('revisions.item', { revision: r.revision })}
              >
                <Group justify="space-between" align="flex-start" wrap="nowrap">
                  <div>
                    <Text fw={600} size="sm">
                      {t('revisions.item', { revision: r.revision })}
                    </Text>
                    <Text size="sm">{[r.name, r.headline].filter(Boolean).join(' · ')}</Text>
                    <Text size="xs" c="dimmed">
                      {t('revisions.savedAt', { time: dateTime(r.saved_at) })}
                    </Text>
                    <Text size="xs" c="dimmed">
                      {t('revisions.template', { template: t(`templates.${r.template_id}.name`) })}
                    </Text>
                  </div>
                  <Button
                    size="xs"
                    variant="light"
                    loading={restoring === r.id}
                    disabled={restoring !== null}
                    aria-label={t('revisions.restoreLabel', { revision: r.revision })}
                    onClick={() => {
                      onRestore(r.id, r.revision);
                    }}
                  >
                    {t('revisions.restore')}
                  </Button>
                </Group>
              </Paper>
            ))}
            {revisions.hasNextPage ? (
              <Group>
                <Button
                  variant="default"
                  loading={revisions.isFetchingNextPage}
                  onClick={() => void revisions.fetchNextPage()}
                >
                  {tc('actions.loadMore')}
                </Button>
              </Group>
            ) : null}
            {revisions.isError && items.length > 0 ? <ErrorDisplay error={revisions.error} /> : null}
          </Stack>
        </Drawer.Body>
      </Drawer.Content>
    </Drawer.Root>
  );
}
