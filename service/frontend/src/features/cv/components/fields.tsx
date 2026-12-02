import '@mantine/dates/styles.css';
import { ActionIcon, Button, Group, Stack, TagsInput, Text, Textarea, TextInput } from '@mantine/core';
import { DatesProvider, MonthPickerInput } from '@mantine/dates';
import { IconArrowDown, IconArrowUp, IconPlus, IconTrash } from '@tabler/icons-react';
import 'dayjs/locale/hu';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { fallbackLocale } from '@/shared/i18n';
import { move } from '../model';

/** Month pickers in the interface language. */
export function MonthsProvider({ children }: { children: ReactNode }) {
  const { i18n } = useTranslation();
  return <DatesProvider settings={{ locale: i18n.resolvedLanguage ?? fallbackLocale }}>{children}</DatesProvider>;
}

export interface MonthFieldProps {
  label: string;
  value: string | undefined;
  onChange: (value: string) => void;
  required?: boolean;
  description?: string;
  error?: string | null;
}

/** A CV date as a month (YYYY-MM); cleared to "". */
export function MonthField({ label, value, onChange, required, description, error }: MonthFieldProps) {
  const { t } = useTranslation('cv');
  const picked = value && value.length >= 7 ? `${value.slice(0, 7)}-01` : null;
  return (
    <MonthPickerInput
      label={label}
      description={description}
      placeholder={t('fields.monthPlaceholder')}
      value={picked}
      onChange={(next) => {
        onChange(next ? next.slice(0, 7) : '');
      }}
      valueFormat={t('monthFormat')}
      clearable={!required}
      required={required}
      error={error}
      clearButtonProps={{ 'aria-label': t('actions.remove') }}
      popoverProps={{ withinPortal: true }}
    />
  );
}

export interface TextFieldProps {
  label: string;
  value: string | undefined;
  onChange: (value: string) => void;
  required?: boolean;
  description?: string;
  error?: string | null;
  multiline?: boolean;
  type?: 'text' | 'email' | 'tel' | 'url';
  autoComplete?: string;
  maxLength?: number;
}

export function TextField({
  label,
  value,
  onChange,
  required,
  description,
  error,
  multiline,
  type = 'text',
  autoComplete,
  maxLength,
}: TextFieldProps) {
  if (multiline) {
    return (
      <Textarea
        label={label}
        description={description}
        value={value ?? ''}
        onChange={(e) => {
          onChange(e.currentTarget.value);
        }}
        autosize
        minRows={3}
        maxRows={12}
        required={required}
        error={error}
        maxLength={maxLength}
      />
    );
  }
  return (
    <TextInput
      label={label}
      description={description}
      value={value ?? ''}
      onChange={(e) => {
        onChange(e.currentTarget.value);
      }}
      type={type}
      required={required}
      error={error}
      autoComplete={autoComplete}
      maxLength={maxLength}
    />
  );
}

export interface KeywordsFieldProps {
  label: string;
  value: string[] | undefined;
  onChange: (value: string[]) => void;
}

/** Short texts as tags (keywords, courses). */
export function KeywordsField({ label, value, onChange }: KeywordsFieldProps) {
  const { t } = useTranslation('cv');
  return (
    <TagsInput
      label={label}
      description={t('fields.keywordsDescription')}
      value={value ?? []}
      onChange={onChange}
      clearable
      clearButtonProps={{ 'aria-label': t('actions.remove') }}
      splitChars={[',', ';']}
      maxTags={50}
    />
  );
}

export interface BulletsFieldProps {
  label: string;
  value: string[] | undefined;
  onChange: (value: string[]) => void;
}

/** Bullet points: one input each, reorder with the arrows, add and remove. */
export function BulletsField({ label, value, onChange }: BulletsFieldProps) {
  const { t } = useTranslation('cv');
  const bullets = value ?? [];
  return (
    <Stack gap={6}>
      <Text size="sm" fw={500} component="span">
        {label}
      </Text>
      {bullets.map((bullet, index) => {
        const name = t('fields.highlight', { number: index + 1 });
        return (
          <Group key={index} gap={4} wrap="nowrap" align="flex-start">
            <Textarea
              style={{ flex: 1 }}
              aria-label={name}
              value={bullet}
              autosize
              minRows={1}
              maxRows={6}
              maxLength={500}
              onChange={(e) => {
                const next = [...bullets];
                next[index] = e.currentTarget.value;
                onChange(next);
              }}
            />
            <ActionIcon
              variant="subtle"
              aria-label={t('actions.moveItemUp', { item: name })}
              disabled={index === 0}
              onClick={() => {
                onChange(move(bullets, index, -1));
              }}
            >
              <IconArrowUp size={16} aria-hidden />
            </ActionIcon>
            <ActionIcon
              variant="subtle"
              aria-label={t('actions.moveItemDown', { item: name })}
              disabled={index === bullets.length - 1}
              onClick={() => {
                onChange(move(bullets, index, 1));
              }}
            >
              <IconArrowDown size={16} aria-hidden />
            </ActionIcon>
            <ActionIcon
              variant="subtle"
              color="red"
              aria-label={t('actions.removeItem', { item: name })}
              onClick={() => {
                onChange(bullets.filter((_, i) => i !== index));
              }}
            >
              <IconTrash size={16} aria-hidden />
            </ActionIcon>
          </Group>
        );
      })}
      <Group>
        <Button
          size="xs"
          variant="light"
          leftSection={<IconPlus size={14} aria-hidden />}
          disabled={bullets.length >= 30}
          onClick={() => {
            onChange([...bullets, '']);
          }}
        >
          {t('add.highlight')}
        </Button>
      </Group>
    </Stack>
  );
}
