import { ActionIcon, Alert, Badge, Button, Group, Paper, Stack, Switch, Text, Textarea, TextInput, Title } from '@mantine/core';
import { IconArrowDown, IconArrowUp } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import {
  editableFields,
  editorRows,
  itemLabel,
  itemSections,
  moveItem,
  setField,
  setShown,
  toInput,
  type CvDocument,
  type ItemSection,
  type Tailoring,
} from '../model';
import { useSaveDocument } from '../mutations';
import { FindingList } from './MatchPanel';

interface EditorProps {
  tailoring: Tailoring;
  source: CvDocument;
  document: CvDocument;
  onReload: () => void;
}

function SectionEditor({
  section,
  source,
  doc,
  onChange,
  raw,
  onRaw,
}: {
  section: ItemSection;
  source: CvDocument;
  doc: CvDocument;
  onChange: (next: CvDocument) => void;
  raw: Readonly<Record<string, string>>;
  onRaw: (key: string, value: string) => void;
}) {
  const { t } = useTranslation('tailoring');
  const rows = editorRows(source, doc, section);
  if (rows.length === 0) return null;
  const shownCount = rows.filter((r) => r.shown).length;
  const fields = editableFields[section];
  return (
    <Stack gap="xs" component="section" aria-labelledby={`edit-${section}`}>
      <Title order={3} size="h5" id={`edit-${section}`}>
        {t(`honesty.sections.${section}`)}
      </Title>
      {rows.map(({ item, shown }, index) => {
        const name = itemLabel(section, item);
        return (
          <Paper key={item.id} withBorder p="sm" component="article" aria-label={name}>
            <Group justify="space-between" wrap="nowrap" align="flex-start" gap="xs">
              <Text size="sm" fw={600} style={{ overflowWrap: 'anywhere', minWidth: 0 }}>
                {name}
              </Text>
              <Group gap={4} wrap="nowrap">
                {shown ? (
                  <>
                    <ActionIcon
                      variant="subtle"
                      aria-label={t('editor.moveUp', { name })}
                      disabled={index === 0}
                      onClick={() => {
                        onChange(moveItem(doc, section, item.id, -1));
                      }}
                    >
                      <IconArrowUp size={16} aria-hidden />
                    </ActionIcon>
                    <ActionIcon
                      variant="subtle"
                      aria-label={t('editor.moveDown', { name })}
                      disabled={index >= shownCount - 1}
                      onClick={() => {
                        onChange(moveItem(doc, section, item.id, 1));
                      }}
                    >
                      <IconArrowDown size={16} aria-hidden />
                    </ActionIcon>
                  </>
                ) : (
                  <Badge color="gray" variant="light">
                    {t('editor.leftOut')}
                  </Badge>
                )}
                <Switch
                  checked={shown}
                  aria-label={t('editor.shown', { name })}
                  onChange={(event) => {
                    onChange(setShown(source, doc, section, item.id, event.currentTarget.checked));
                  }}
                />
              </Group>
            </Group>
            {shown
              ? fields.map((f) => {
                  const key = `${item.id}/${f.name}`;
                  return (
                    <Textarea
                      key={f.name}
                      mt="xs"
                      label={t(`editor.fields.${f.name}`)}
                      value={raw[key] ?? toInput(f.kind, item[f.name])}
                      autosize
                      minRows={f.kind === 'lines' ? 3 : f.kind === 'text' ? 2 : 1}
                      maxRows={12}
                      onChange={(event) => {
                        const value = event.currentTarget.value;
                        onRaw(key, value);
                        onChange(setField(doc, section, item.id, f.name, f.kind, value));
                      }}
                    />
                  );
                })
              : null}
          </Paper>
        );
      })}
    </Stack>
  );
}

/**
 * A focused editor of the tailored CV: headline, summary, which entries show and in which order,
 * and their rephrasable texts. Saved explicitly (with the revision it was loaded with); what the
 * owner adds is theirs, and the backend only reports what the main CV does not have.
 */
export function DocumentEditor({ tailoring, source, document, onReload }: EditorProps) {
  const { t } = useTranslation('tailoring');
  const save = useSaveDocument(tailoring.id);
  const [doc, setDoc] = useState<CvDocument>(document);
  const [dirty, setDirty] = useState(false);
  // What the owner typed into list fields, as typed (the document keeps them without blank lines).
  const [raw, setRaw] = useState<Record<string, string>>({});
  const change = (next: CvDocument) => {
    setDoc(next);
    setDirty(true);
  };
  const conflict = isApiError(save.error) && save.error.statusName === 'TAILORING_REVISION_CONFLICT';
  const unverified = tailoring.honesty_report?.user_unverified ?? [];
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="editor-title">
        <Title order={2} size="h4" id="editor-title" mb={4}>
          {t('editor.title')}
        </Title>
        <Text size="xs" c="dimmed" mb="sm">
          {t('editor.hint')}
        </Text>
        <form
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            // mutateAsync: the saved revision reloads the tailoring, which remounts this editor
            // before mutate's own callbacks would run.
            save
              .mutateAsync({ revision: tailoring.revision, document: doc })
              .then(() => {
                setDirty(false);
                notify({ message: t('editor.saved') });
              })
              .catch(() => undefined);
          }}
        >
          <Stack gap="md">
            <TextInput
              label={t('editor.headline')}
              value={doc.basics.headline}
              maxLength={150}
              onChange={(event) => {
                change({ ...doc, basics: { ...doc.basics, headline: event.currentTarget.value } });
              }}
            />
            <Textarea
              label={t('editor.summary')}
              value={doc.basics.summary}
              autosize
              minRows={3}
              maxRows={10}
              maxLength={2000}
              onChange={(event) => {
                change({ ...doc, basics: { ...doc.basics, summary: event.currentTarget.value } });
              }}
            />
            {itemSections.map((section) => (
              <SectionEditor
                key={section}
                section={section}
                source={source}
                doc={doc}
                onChange={change}
                raw={raw}
                onRaw={(key, value) => {
                  setRaw((r) => ({ ...r, [key]: value }));
                }}
              />
            ))}
            {conflict ? (
              <Alert color="red" variant="light">
                <Stack gap="xs">
                  <Text size="sm">{t('editor.conflict')}</Text>
                  <Group>
                    <Button size="xs" variant="light" color="red" onClick={onReload}>
                      {t('editor.reload')}
                    </Button>
                  </Group>
                </Stack>
              </Alert>
            ) : save.isError ? (
              <ErrorDisplay error={save.error} />
            ) : null}
            <Group gap="xs" style={{ position: 'sticky', bottom: 0 }}>
              <Button type="submit" loading={save.isPending} disabled={!dirty}>
                {t('editor.save')}
              </Button>
              <Button
                variant="default"
                disabled={!dirty || save.isPending}
                onClick={() => {
                  setDoc(document);
                  setRaw({});
                  setDirty(false);
                  save.reset();
                }}
              >
                {t('editor.discard')}
              </Button>
              {dirty ? (
                <Badge color="accent" variant="light" role="status">
                  {t('editor.unsaved')}
                </Badge>
              ) : null}
            </Group>
          </Stack>
        </form>
      </Paper>
      {unverified.length > 0 ? (
        <Paper withBorder p="md" component="section" aria-labelledby="editor-unverified">
          <Title order={2} size="h4" id="editor-unverified" mb="xs">
            {t('honesty.userTitle')}
          </Title>
          <Text size="sm" mb="sm">
            {t('honesty.userIntro')}
          </Text>
          <FindingList findings={unverified} id="editor-unverified" />
        </Paper>
      ) : null}
    </Stack>
  );
}
