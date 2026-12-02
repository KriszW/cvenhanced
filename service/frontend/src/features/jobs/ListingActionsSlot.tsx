import { Badge, Group, Paper, Text, Title } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import { useSlot } from '@/shared/registry';

/**
 * SLOT "jobs.listing.actions" (src/shared/registry/slots.ts): where the tailoring slice puts
 * "Tailor CV" for this listing. A feature fills it with `slots: { 'jobs.listing.actions': … }` in
 * its manifest; this feature never imports it. Until one does, a placeholder says what will come.
 */
export function ListingActionsSlot({ listingId, listingTitle }: { listingId: string; listingTitle: string }) {
  const { t } = useTranslation('jobs');
  const { t: tc } = useTranslation();
  const contributions = useSlot('jobs.listing.actions');
  if (contributions.length > 0) {
    return (
      <>
        {contributions.map((Contribution, i) => (
          <Contribution key={i} listingId={listingId} listingTitle={listingTitle} />
        ))}
      </>
    );
  }
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="listing-tailor" data-slot="jobs.listing.actions">
      <Group justify="space-between" wrap="nowrap" gap="sm">
        <Group gap="xs" wrap="nowrap">
          <IconSparkles size={18} aria-hidden />
          <Title order={2} size="h4" id="listing-tailor">
            {t('slot.tailorTitle')}
          </Title>
        </Group>
        <Badge variant="outline" color="gray">
          {tc('status.coming-soon')}
        </Badge>
      </Group>
      <Text size="sm" mt="xs">
        {t('slot.tailorSoon')}
      </Text>
    </Paper>
  );
}
