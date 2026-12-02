import { Button, Group, Stack } from '@mantine/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { AppModal } from '@/shared/ui/AppModal';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import { fromListing, setField, toUpdate, validateListing, type FormErrors, type ListingFormField } from './form';
import { ListingFields } from './ListingFields';
import { useUpdateListing } from './mutations';

const required: readonly ListingFormField[] = ['title'];

function EditForm({ listing, onClose }: { listing: Schemas['Listing']; onClose: () => void }) {
  const { t } = useTranslation('jobs');
  const { t: tc } = useTranslation();
  const update = useUpdateListing(listing.id);
  const [values, setValues] = useState(() => fromListing(listing));
  const [errors, setErrors] = useState<FormErrors>({});
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        const found = validateListing(values, required);
        setErrors(found);
        if (Object.keys(found).length > 0) return;
        update.mutate(toUpdate(values), {
          onSuccess: () => {
            notify({ message: t('edit.saved') });
            onClose();
          },
        });
      }}
      noValidate
    >
      <Stack gap="md">
        <ListingFields
          id="edit-listing"
          values={values}
          errors={errors}
          required={required}
          onChange={(field, value) => {
            setValues((v) => setField(v, field, value));
          }}
        />
        {update.isError ? <ErrorDisplay error={update.error} /> : null}
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>
            {tc('actions.cancel')}
          </Button>
          <Button type="submit" loading={update.isPending}>
            {t('edit.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

/** Edits the listing's fields; a field changed here is never overwritten by a later capture. */
export function EditListingModal({ listing, opened, onClose }: { listing: Schemas['Listing']; opened: boolean; onClose: () => void }) {
  const { t } = useTranslation('jobs');
  return (
    <AppModal opened={opened} onClose={onClose} title={t('edit.title')} size="xl" closeOnClickOutside={false}>
      {opened ? <EditForm listing={listing} onClose={onClose} /> : null}
    </AppModal>
  );
}
