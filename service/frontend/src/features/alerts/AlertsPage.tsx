import { Stack } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { PageHeader } from '@/shared/ui/PageHeader';
import classes from './AlertsPage.module.css';
import { DeliveryCard } from './DeliveryCard';
import { FilterSection } from './FilterSection';
import { InboxSection } from './InboxSection';

export default function AlertsPage() {
  const { t } = useTranslation('alerts');
  return (
    <Stack gap="lg">
      <PageHeader title={t('title')} description={t('description')} />
      <div className={classes['layout']}>
        <div className={classes['delivery']}>
          <DeliveryCard />
        </div>
        <div className={classes['inbox']}>
          <InboxSection />
        </div>
        <div className={classes['filter']}>
          <FilterSection />
        </div>
      </div>
    </Stack>
  );
}
