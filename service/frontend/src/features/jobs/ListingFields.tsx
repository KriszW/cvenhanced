import { Select, SimpleGrid, Stack, TextInput, Textarea } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { limits, workplaces, type FormError, type FormErrors, type ListingFormField, type ListingFormValues } from './form';

// The select's value for "not stated" (a select cannot hold an empty value).
const noWorkplace = 'none';

export interface ListingFieldsProps {
  values: ListingFormValues;
  errors: FormErrors;
  onChange: (field: ListingFormField, value: string) => void;
  /** Fields the form needs (marked required). */
  required: readonly ListingFormField[];
  /** Leave out the text and the address (the add page shows them first). */
  withoutText?: boolean;
  /** Only the text and the address. */
  textOnly?: boolean;
  /** Prefix of the fields' ids. */
  id: string;
}

/** The listing's fields, shared by "Add listing" and "Edit listing". */
export function ListingFields({ values, errors, onChange, required, withoutText = false, textOnly = false, id }: ListingFieldsProps) {
  const { t } = useTranslation('jobs');
  const errorText = (error: FormError | undefined) => {
    if (!error) return undefined;
    switch (error.key) {
      case 'required':
        return t('form.required');
      case 'invalidUrl':
        return t('form.invalidUrl');
      case 'invalidLanguage':
        return t('form.invalidLanguage');
      case 'tooLong':
        return t('form.tooLong', { max: error.max });
      case 'tooMany':
        return t('form.tooMany', { max: error.max });
    }
  };
  const text = (field: ListingFormField, label: string, extra: { description?: string; maxLength?: number; type?: 'url' } = {}) => (
    <TextInput
      id={`${id}-${field}`}
      label={label}
      description={extra.description}
      type={extra.type}
      value={values[field]}
      onChange={(event) => {
        onChange(field, event.currentTarget.value);
      }}
      maxLength={extra.maxLength ?? limits.field}
      required={required.includes(field)}
      error={errorText(errors[field])}
      autoComplete="off"
    />
  );
  const lines = (field: ListingFormField, label: string, description: string) => (
    <Textarea
      id={`${id}-${field}`}
      label={label}
      description={description}
      value={values[field]}
      onChange={(event) => {
        onChange(field, event.currentTarget.value);
      }}
      autosize
      minRows={2}
      maxRows={10}
      error={errorText(errors[field])}
    />
  );
  const workplaceOptions = [
    { value: noWorkplace, label: t('form.workplaceNone') },
    ...workplaces.map((w) => ({ value: w, label: t(`workplace.${w}`) })),
  ];

  return (
    <Stack gap="md">
      {withoutText ? null : (
        <>
          {text('url', t('form.url'), { description: t('form.urlHint'), maxLength: limits.url, type: 'url' })}
          <Textarea
            id={`${id}-description`}
            label={t('form.description')}
            description={t('form.descriptionHint')}
            value={values.description}
            onChange={(event) => {
              onChange('description', event.currentTarget.value);
            }}
            autosize
            minRows={6}
            maxRows={16}
            maxLength={limits.description}
            required={required.includes('description')}
            error={errorText(errors.description)}
          />
        </>
      )}
      {textOnly ? null : (
        <>
      <SimpleGrid cols={{ base: 1, sm: 2 }} spacing="md">
        {text('title', t('form.title'))}
        {text('company', t('form.company'))}
        {text('location', t('form.location'))}
        {text('employmentType', t('form.employmentType'))}
        <Select
          id={`${id}-workplaceType`}
          label={t('form.workplaceType')}
          data={workplaceOptions}
          value={values.workplaceType || noWorkplace}
          onChange={(value) => {
            onChange('workplaceType', value === null || value === noWorkplace ? '' : value);
          }}
          allowDeselect={false}
        />
        {text('salaryText', t('form.salary'))}
        {text('language', t('form.language'), { description: t('form.languageHint'), maxLength: 35 })}
        {text('applyUrl', t('form.applyUrl'), { maxLength: limits.url, type: 'url' })}
      </SimpleGrid>
      {lines('requirements', t('form.requirements'), t('form.itemsHint'))}
      {lines('niceToHave', t('form.niceToHave'), t('form.itemsHint'))}
      {lines('responsibilities', t('form.responsibilities'), t('form.itemsHint'))}
      {lines('benefits', t('form.benefits'), t('form.itemsHint'))}
      {lines('extraInfo', t('form.extraInfo'), t('form.extraInfoHint'))}
        </>
      )}
    </Stack>
  );
}
