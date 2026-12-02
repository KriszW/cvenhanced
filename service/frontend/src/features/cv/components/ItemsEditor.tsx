import { ActionIcon, Button, Group, Paper, Select, SimpleGrid, Stack, Text } from '@mantine/core';
import { IconArrowDown, IconArrowUp, IconPlus, IconTrash } from '@tabler/icons-react';
import { useTranslation } from 'react-i18next';
import type en from '../locales/en.json';
import { employmentTypes, fluencies, move, type CvItem, type Problems } from '../model';
import { BulletsField, KeywordsField, MonthField, TextField } from './fields';

export type FieldLabel = keyof typeof en.fields;

/** One field of an item: its key in the item, how it is edited and its label. */
export interface FieldSpec {
  key: string;
  kind: 'text' | 'textarea' | 'url' | 'month' | 'fluency' | 'employmentType' | 'bullets' | 'tags';
  label: FieldLabel;
  description?: FieldLabel;
  required?: boolean;
  /** Takes the whole row. */
  wide?: boolean;
}

export interface ItemsEditorProps {
  items: CvItem[];
  onChange: (items: CvItem[]) => void;
  specs: readonly FieldSpec[];
  /** Field path prefix of the problems ("work"). */
  path: string;
  problems: Problems;
  /** The item's name in headings and button labels. */
  titleOf: (item: CvItem) => string;
  addLabel: string;
  newItem: () => CvItem;
  maxItems: number;
}

const noEmploymentType = 'none';
const employmentOptions = [noEmploymentType, ...employmentTypes] as const;

function str(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function strings(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((v): v is string => typeof v === 'string') : [];
}

/** A list of items of one section: each a card with its fields, reordered with the arrows. */
export function ItemsEditor({
  items,
  onChange,
  specs,
  path,
  problems,
  titleOf,
  addLabel,
  newItem,
  maxItems,
}: ItemsEditorProps) {
  const { t } = useTranslation('cv');
  const update = (index: number, patch: Record<string, unknown>) => {
    onChange(items.map((item, i) => (i === index ? { ...item, ...patch } : item)));
  };
  const problemText = (index: number, key: string) => {
    const problem = problems[`${path}.${String(index)}.${key}`];
    return problem ? t(`problems.${problem}`) : null;
  };

  return (
    <Stack gap="sm">
      {items.map((item, index) => {
        const named = titleOf(item);
        const title = named !== '' ? named : t('untitled');
        return (
          <Paper key={item.id} withBorder p="sm" component="article" aria-label={title}>
            <Group justify="space-between" wrap="nowrap" mb="xs">
              <Text fw={600} size="sm" truncate>
                {title}
              </Text>
              <Group gap={4} wrap="nowrap">
                <ActionIcon
                  variant="subtle"
                  aria-label={t('actions.moveItemUp', { item: title })}
                  disabled={index === 0}
                  onClick={() => {
                    onChange(move(items, index, -1));
                  }}
                >
                  <IconArrowUp size={16} aria-hidden />
                </ActionIcon>
                <ActionIcon
                  variant="subtle"
                  aria-label={t('actions.moveItemDown', { item: title })}
                  disabled={index === items.length - 1}
                  onClick={() => {
                    onChange(move(items, index, 1));
                  }}
                >
                  <IconArrowDown size={16} aria-hidden />
                </ActionIcon>
                <ActionIcon
                  variant="subtle"
                  color="red"
                  aria-label={t('actions.removeItem', { item: title })}
                  onClick={() => {
                    onChange(items.filter((_, i) => i !== index));
                  }}
                >
                  <IconTrash size={16} aria-hidden />
                </ActionIcon>
              </Group>
            </Group>
            <SimpleGrid cols={{ base: 1, sm: 2 }} spacing="sm" verticalSpacing="xs">
              {specs.map((spec) => {
                const label = t(`fields.${spec.label}`);
                const description = spec.description ? t(`fields.${spec.description}`) : undefined;
                const error = problemText(index, spec.key);
                const span =
                  spec.wide === true || spec.kind === 'bullets' || spec.kind === 'textarea' || spec.kind === 'tags';
                const set = (value: unknown) => {
                  update(index, { [spec.key]: value });
                };
                let field;
                switch (spec.kind) {
                  case 'month':
                    field = (
                      <MonthField
                        label={label}
                        description={description}
                        required={spec.required}
                        error={error}
                        value={str(item[spec.key])}
                        onChange={set}
                      />
                    );
                    break;
                  case 'fluency':
                    field = (
                      <Select
                        label={label}
                        required
                        allowDeselect={false}
                        value={str(item[spec.key])}
                        onChange={(v) => {
                          if (v) set(v);
                        }}
                        data={fluencies.map((f) => ({ value: f, label: t(`fluency.${f}`) }))}
                      />
                    );
                    break;
                  case 'employmentType':
                    field = (
                      <Select
                        label={label}
                        value={str(item[spec.key]) === '' ? noEmploymentType : str(item[spec.key])}
                        allowDeselect={false}
                        onChange={(v) => {
                          set(!v || v === noEmploymentType ? '' : v);
                        }}
                        data={employmentOptions.map((e) => ({ value: e, label: t(`employmentTypes.${e}`) }))}
                      />
                    );
                    break;
                  case 'bullets':
                    field = <BulletsField label={label} value={strings(item[spec.key])} onChange={set} />;
                    break;
                  case 'tags':
                    field = <KeywordsField label={label} value={strings(item[spec.key])} onChange={set} />;
                    break;
                  default:
                    field = (
                      <TextField
                        label={label}
                        description={description}
                        required={spec.required}
                        error={error}
                        value={str(item[spec.key])}
                        onChange={set}
                        multiline={spec.kind === 'textarea'}
                        type={spec.kind === 'url' ? 'url' : 'text'}
                      />
                    );
                }
                return (
                  <div key={spec.key} style={span ? { gridColumn: '1 / -1' } : undefined}>
                    {field}
                  </div>
                );
              })}
            </SimpleGrid>
          </Paper>
        );
      })}
      <Group>
        <Button
          variant="light"
          leftSection={<IconPlus size={16} aria-hidden />}
          disabled={items.length >= maxItems}
          onClick={() => {
            onChange([...items, newItem()]);
          }}
        >
          {addLabel}
        </Button>
      </Group>
    </Stack>
  );
}
