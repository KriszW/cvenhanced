import { ColorSwatch, Group, Radio, SegmentedControl, Select, SimpleGrid, Stack, Switch, Text } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { accents, cvLanguages, templateIds, type CvAccent, type CvDocument, type CvLayout } from '../model';

// A hint of each accent in the app's own palette (the CV's exact colours live in the backend's
// renderer); the preview shows the real one.
const swatches: Record<CvAccent, string> = {
  slate: 'var(--mantine-color-gray-7)',
  blue: 'var(--mantine-color-blue-8)',
  teal: 'var(--mantine-color-teal-9)',
  green: 'var(--mantine-color-green-9)',
  burgundy: 'var(--mantine-color-red-9)',
  plum: 'var(--mantine-color-grape-9)',
};

const fontScales = ['small', 'normal', 'large'] as const;

export interface LayoutEditorProps {
  doc: CvDocument;
  onChange: (layout: CvLayout) => void;
}

/** Template, accent, paper, text size, the CV's language and the photo switch. */
export function LayoutEditor({ doc, onChange }: LayoutEditorProps) {
  const { t } = useTranslation('cv');
  const layout = doc.layout;
  const set = (patch: Partial<CvLayout>) => {
    onChange({ ...layout, ...patch });
  };
  const language = (cvLanguages as readonly string[]).includes(layout.language) ? layout.language : 'en';

  return (
    <Stack gap="md">
      <Radio.Group
        label={t('layout.template')}
        value={layout.template_id}
        onChange={(v) => {
          const id = templateIds.find((x) => x === v);
          if (id) set({ template_id: id });
        }}
      >
        <SimpleGrid cols={{ base: 1, sm: 3 }} spacing="sm" mt="xs">
          {templateIds.map((id) => (
            <Radio.Card key={id} value={id} p="sm" radius="md">
              <Group wrap="nowrap" align="flex-start" gap="sm">
                <Radio.Indicator />
                <div>
                  <Text fw={600} size="sm">
                    {t(`templates.${id}.name`)}
                  </Text>
                  <Text size="xs" c="dimmed">
                    {t(`templates.${id}.description`)}
                  </Text>
                </div>
              </Group>
            </Radio.Card>
          ))}
        </SimpleGrid>
      </Radio.Group>

      <Radio.Group
        label={t('layout.accent')}
        value={layout.accent}
        onChange={(v) => {
          const accent = accents.find((x) => x === v);
          if (accent) set({ accent });
        }}
      >
        <Group gap="md" mt="xs">
          {accents.map((accent) => (
            <Radio
              key={accent}
              value={accent}
              label={
                <Group gap={6} wrap="nowrap">
                  <ColorSwatch color={swatches[accent]} size={16} aria-hidden />
                  <span>{t(`accents.${accent}`)}</span>
                </Group>
              }
            />
          ))}
        </Group>
      </Radio.Group>

      <SimpleGrid cols={{ base: 1, sm: 3 }} spacing="md">
        <Stack gap={4}>
          <Text size="sm" fw={500} id="cv-page-size">
            {t('layout.pageSize')}
          </Text>
          <SegmentedControl
            aria-labelledby="cv-page-size"
            value={layout.page_size}
            onChange={(v) => {
              set({ page_size: v === 'Letter' ? 'Letter' : 'A4' });
            }}
            data={[
              { value: 'A4', label: t('pageSizes.A4') },
              { value: 'Letter', label: t('pageSizes.Letter') },
            ]}
          />
        </Stack>
        <Stack gap={4}>
          <Text size="sm" fw={500} id="cv-font-scale">
            {t('layout.fontScale')}
          </Text>
          <SegmentedControl
            aria-labelledby="cv-font-scale"
            value={layout.font_scale}
            onChange={(v) => {
              set({ font_scale: v === 'small' || v === 'large' ? v : 'normal' });
            }}
            data={fontScales.map((s) => ({ value: s, label: t(`fontScales.${s}`) }))}
          />
        </Stack>
        <Select
          label={t('layout.language')}
          description={t('layout.languageDescription')}
          value={language}
          allowDeselect={false}
          onChange={(v) => {
            if (v) set({ language: v });
          }}
          data={cvLanguages.map((l) => ({ value: l, label: t(`cvLanguages.${l}`) }))}
        />
      </SimpleGrid>

      <Switch
        label={t('layout.photoVisible')}
        checked={layout.photo_visible}
        onChange={(e) => {
          set({ photo_visible: e.currentTarget.checked });
        }}
      />
      <Text size="xs" c="dimmed">
        {t('layout.sectionsHelp')}
      </Text>
    </Stack>
  );
}
