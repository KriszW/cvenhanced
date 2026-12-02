import { Alert, Anchor, Button, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import { AiError } from './AiError';
import {
  emptyForm,
  setField,
  toManualListing,
  validateListing,
  withExtraction,
  type FormErrors,
  type ListingFormField,
} from './form';
import { listingPath } from './format';
import { ListingFields } from './ListingFields';
import { useCreateManualListing, useExtractListing } from './mutations';

const required: readonly ListingFormField[] = ['title', 'company', 'description'];

/** The listing a refusal names (LISTING_ALREADY_SAVED carries its id). */
function savedListingId(error: unknown): string | null {
  if (!isApiError(error) || error.statusName !== 'LISTING_ALREADY_SAVED') return null;
  const id = error.details?.['listing_id'];
  return typeof id === 'string' ? id : null;
}

function ExtractionNote({ dropped }: { dropped: Schemas['ListingDropped'] }) {
  const { t } = useTranslation('jobs');
  return (
    <Alert color="brand" variant="light" icon={<IconSparkles aria-hidden />} role="status">
      <Stack gap={4}>
        <Text size="sm">{t('addPage.extracted')}</Text>
        {dropped.total > 0 ? <Text size="sm">{t('refine.dropped', { count: dropped.total })}</Text> : null}
      </Stack>
    </Alert>
  );
}

/** "Add listing": paste the text, optionally let AI fill the fields, check them, save. */
export function AddListing() {
  const { t } = useTranslation('jobs');
  const navigate = useNavigate();
  const [values, setValues] = useState(emptyForm);
  const [errors, setErrors] = useState<FormErrors>({});
  const extract = useExtractListing();
  const create = useCreateManualListing();
  const change = (field: ListingFormField, value: string) => {
    setValues((v) => setField(v, field, value));
  };

  const runExtraction = () => {
    if (values.description.trim() === '') {
      setErrors({ description: { key: 'required' } });
      return;
    }
    const found = validateListing(values, []);
    const textErrors: FormErrors = {};
    if (found.url) textErrors.url = found.url;
    if (found.description) textErrors.description = found.description;
    setErrors(textErrors);
    if (Object.keys(textErrors).length > 0) return;
    const body: Schemas['ListingExtractRequest'] = { page_text: values.description };
    if (values.url.trim()) body.url = values.url.trim();
    if (values.title.trim()) body.page_title = values.title.trim();
    extract.mutate(body, {
      onSuccess: (result) => {
        setValues((v) => withExtraction(v, result.listing));
      },
    });
  };

  const save = () => {
    const found = validateListing(values, required);
    setErrors(found);
    if (Object.keys(found).length > 0) return;
    create.mutate(toManualListing(values), {
      onSuccess: (saved) => {
        notify({ message: t('addPage.saved') });
        void navigate(listingPath(saved.listing.id));
      },
    });
  };
  const existing = savedListingId(create.error);

  return (
    <Stack gap="lg">
      <div>
        <Title order={1}>{t('addPage.title')}</Title>
        <Text mt="xs">{t('addPage.intro')}</Text>
      </div>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
        noValidate
      >
        <Stack gap="lg">
          <Paper withBorder p="md">
            <Stack gap="md">
              <ListingFields
                id="add-listing-text"
                values={values}
                errors={errors}
                required={required}
                onChange={change}
                textOnly
              />
              <Group gap="sm" align="center" wrap="wrap">
                <Button
                  variant="light"
                  leftSection={<IconSparkles size={16} aria-hidden />}
                  loading={extract.isPending}
                  onClick={runExtraction}
                >
                  {t('addPage.extract')}
                </Button>
                <Text size="xs" c="dimmed">
                  {t('addPage.extractHint')}
                </Text>
              </Group>
              {extract.isError ? <AiError error={extract.error} /> : null}
              {extract.isSuccess ? <ExtractionNote dropped={extract.data.dropped} /> : null}
            </Stack>
          </Paper>
          <ListingFields
            id="add-listing"
            values={values}
            errors={errors}
            required={required}
            onChange={change}
            withoutText
          />
          {create.isError ? (
            <Stack gap="xs">
              <ErrorDisplay error={create.error} />
              {existing ? (
                <Anchor component={Link} to={listingPath(existing)}>
                  {t('addPage.openSaved')}
                </Anchor>
              ) : null}
            </Stack>
          ) : null}
          <Group>
            <Button type="submit" loading={create.isPending}>
              {t('addPage.save')}
            </Button>
            <Button component={Link} to="/jobs" variant="default">
              {t('addPage.cancel')}
            </Button>
          </Group>
        </Stack>
      </form>
    </Stack>
  );
}
