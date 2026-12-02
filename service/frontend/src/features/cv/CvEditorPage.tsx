import {
  Accordion,
  ActionIcon,
  Alert,
  Badge,
  Button,
  Grid,
  Group,
  Stack,
  Tabs,
  Text,
  TextInput,
  Title,
} from '@mantine/core';
import { useMediaQuery, useViewportSize } from '@mantine/hooks';
import { IconArrowDown, IconArrowUp, IconEye, IconEyeOff, IconFileImport, IconHistory, IconPlus, IconTrash, IconWand } from '@tabler/icons-react';
import { useCallback, useMemo, useReducer, useState, type JSX, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { Schemas } from '@/shared/api/client';
import { useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { BasicsEditor } from './components/BasicsEditor';
import { Downloads } from './components/Downloads';
import { MonthsProvider, TextField } from './components/fields';
import { ItemsEditor } from './components/ItemsEditor';
import { LayoutEditor } from './components/LayoutEditor';
import { PreviewPane } from './components/PreviewPane';
import { RevisionsDrawer } from './components/RevisionsDrawer';
import { customItemFields, sectionSpecs } from './components/sectionSpecs';
import { editorReducer, initialState, saveStatus, type EditorState } from './editorReducer';
import {
  customKey,
  emptyDocument,
  isHidden,
  items,
  listSections,
  maxPhotoBytes,
  moveSection,
  newCustomItem,
  newCustomSection,
  newItem,
  problems as findProblems,
  removeCustomSection,
  sectionOrder,
  toggleHidden,
  withItems,
  type CvDocument,
  type ListSection,
  type SectionKey,
} from './model';
import { useDeleteCvPhoto, useRestoreCvRevision, useSaveCv, useUploadCvPhoto } from './mutations';
import { useMainCv } from './queries';
import { useAutosave } from './useAutosave';

// Accordion items and tabs (not text).
const openByDefault = ['basics'];
const layoutItem = 'layout';
const basicsItem = 'basics';
const editTab = 'edit';
const previewTab = 'preview';

function StatusLine({ state, hasProblems }: { state: EditorState; hasProblems: boolean }) {
  const { t } = useTranslation('cv');
  const { dateTime } = useFormatters();
  const status = saveStatus(state, hasProblems);
  const color = {
    saved: 'teal',
    saving: 'blue',
    pending: 'gray',
    invalid: 'orange',
    conflict: 'red',
    error: 'red',
    sample: 'accent',
  }[status];
  const text =
    status === 'saved' && state.updatedAt
      ? t('status.savedAt', { time: dateTime(state.updatedAt) })
      : t(`status.${status}`);
  return (
    <Badge variant="dot" color={color} size="lg" radius="sm" role="status" aria-live="polite" tt="none">
      {text}
    </Badge>
  );
}

interface SectionProps {
  value: string;
  title: string;
  hidden?: boolean;
  controls?: ReactNode;
  children: ReactNode;
}

function Section({ value, title, hidden, controls, children }: SectionProps) {
  const { t } = useTranslation('cv');
  return (
    <Accordion.Item value={value}>
      <Group wrap="nowrap" gap={4} pr="xs">
        <Accordion.Control>
          <Group gap="xs" wrap="nowrap">
            <Text fw={600}>{title}</Text>
            {hidden ? (
              <Badge size="sm" variant="outline" color="gray">
                {t('sections.hidden')}
              </Badge>
            ) : null}
          </Group>
        </Accordion.Control>
        {controls}
      </Group>
      <Accordion.Panel>{children}</Accordion.Panel>
    </Accordion.Item>
  );
}

function OrderControls({
  doc,
  sectionKey,
  title,
  onChange,
}: {
  doc: CvDocument;
  sectionKey: SectionKey;
  title: string;
  onChange: (doc: CvDocument) => void;
}) {
  const { t } = useTranslation('cv');
  const order = sectionOrder(doc);
  const index = order.indexOf(sectionKey);
  const hidden = isHidden(doc, sectionKey);
  return (
    <Group gap={2} wrap="nowrap">
      <ActionIcon
        variant="subtle"
        aria-label={t('actions.moveSectionUp', { section: title })}
        disabled={index <= 0}
        onClick={() => {
          onChange(moveSection(doc, sectionKey, -1));
        }}
      >
        <IconArrowUp size={16} aria-hidden />
      </ActionIcon>
      <ActionIcon
        variant="subtle"
        aria-label={t('actions.moveSectionDown', { section: title })}
        disabled={index === order.length - 1}
        onClick={() => {
          onChange(moveSection(doc, sectionKey, 1));
        }}
      >
        <IconArrowDown size={16} aria-hidden />
      </ActionIcon>
      <ActionIcon
        variant="subtle"
        aria-pressed={hidden}
        aria-label={
          hidden ? t('actions.showSection', { section: title }) : t('actions.hideSection', { section: title })
        }
        onClick={() => {
          onChange(toggleHidden(doc, sectionKey));
        }}
      >
        {hidden ? <IconEyeOff size={16} aria-hidden /> : <IconEye size={16} aria-hidden />}
      </ActionIcon>
    </Group>
  );
}

function isListSection(key: string): key is ListSection {
  return (listSections as readonly string[]).includes(key);
}

interface EditorProps {
  initial: EditorState;
  reload: () => Promise<void>;
}

function Editor({ initial, reload }: EditorProps) {
  const { t } = useTranslation('cv');
  const [state, dispatch] = useReducer(editorReducer, initial);
  const save = useSaveCv();
  const upload = useUploadCvPhoto();
  const removePhoto = useDeleteCvPhoto();
  const restore = useRestoreCvRevision();
  const [historyOpen, setHistoryOpen] = useState(false);
  const [restoring, setRestoring] = useState<string | null>(null);
  const [photoError, setPhotoError] = useState<unknown>(null);
  const wide = useMediaQuery('(min-width: 75em)');
  const { height: viewport } = useViewportSize();

  const doc = state.doc;
  const problems = useMemo(() => findProblems(doc), [doc]);
  const hasProblems = Object.keys(problems).length > 0;
  const { flush } = useAutosave({ state, dispatch, save: save.mutateAsync, blocked: hasProblems });

  const edit = useCallback((update: (d: CvDocument) => CvDocument) => {
    dispatch({ type: 'edit', update });
  }, []);

  const onUpload = async (file: File) => {
    setPhotoError(null);
    if (file.size > maxPhotoBytes) {
      setPhotoError(t('photo.tooLarge'));
      return;
    }
    await flush();
    dispatch({ type: 'pause' });
    try {
      const saved = await upload.mutateAsync(file);
      dispatch({ type: 'photoSaved', photoId: saved.photo_id, revision: saved.revision });
      notify({ message: t('photo.uploaded') });
    } catch (e) {
      setPhotoError(e);
    } finally {
      dispatch({ type: 'resume' });
    }
  };

  const onRemovePhoto = async () => {
    setPhotoError(null);
    await flush();
    dispatch({ type: 'pause' });
    try {
      const saved = await removePhoto.mutateAsync();
      dispatch({ type: 'photoSaved', photoId: null, revision: saved.revision });
      notify({ message: t('photo.removed') });
    } catch (e) {
      setPhotoError(e);
    } finally {
      dispatch({ type: 'resume' });
    }
  };

  const onRestore = async (id: string, revision: number) => {
    setRestoring(id);
    try {
      await flush();
      await restore.mutateAsync(id);
      await reload();
      notify({ message: t('revisions.restored', { revision }) });
      setHistoryOpen(false);
    } catch {
      // shown in the drawer from restore.error
    } finally {
      setRestoring(null);
    }
  };

  const order = sectionOrder(doc);
  const editor = (
    <MonthsProvider>
      <Accordion multiple defaultValue={openByDefault} variant="separated" chevronPosition="left" order={2}>
        <Section value={layoutItem} title={t('sections.layout')}>
          <LayoutEditor
            doc={doc}
            onChange={(layout) => {
              edit((d) => ({ ...d, layout }));
            }}
          />
        </Section>
        <Section value={basicsItem} title={t('sections.basics')}>
          {photoError ? (
            typeof photoError === 'string' ? (
              <Alert color="red" variant="light">
                {photoError}
              </Alert>
            ) : (
              <ErrorDisplay error={photoError} />
            )
          ) : null}
          <BasicsEditor
            doc={doc}
            problems={problems}
            onChange={(basics) => {
              edit((d) => ({ ...d, basics }));
            }}
            photo={{
              photoId: doc.basics.photo_id,
              busy: upload.isPending || removePhoto.isPending,
              onUpload: (file) => void onUpload(file),
              onRemove: () => void onRemovePhoto(),
            }}
          />
        </Section>
        {order.map((key) => {
          if (key === 'summary') {
            const title = t('sections.summary');
            return (
              <Section
                key={key}
                value={key}
                title={title}
                hidden={isHidden(doc, key)}
                controls={
                  <OrderControls
                    doc={doc}
                    sectionKey={key}
                    title={title}
                    onChange={(d) => {
                      edit(() => d);
                    }}
                  />
                }
              >
                <TextField
                  multiline
                  maxLength={2000}
                  value={doc.basics.summary}
                  label={title}
                  onChange={(summary) => {
                    edit((d) => ({ ...d, basics: { ...d.basics, summary } }));
                  }}
                />
              </Section>
            );
          }
          if (isListSection(key)) {
            const list = items(doc, key);
            const title =
              list.length > 0
                ? t('sections.count', { section: t(`sections.${key}`), count: list.length })
                : t(`sections.${key}`);
            const spec = sectionSpecs[key];
            return (
              <Section
                key={key}
                value={key}
                title={title}
                hidden={isHidden(doc, key)}
                controls={
                  <OrderControls
                    doc={doc}
                    sectionKey={key}
                    title={t(`sections.${key}`)}
                    onChange={(d) => {
                      edit(() => d);
                    }}
                  />
                }
              >
                <ItemsEditor
                  items={list}
                  specs={spec.fields}
                  path={key}
                  problems={problems}
                  titleOf={spec.titleOf}
                  addLabel={t(`add.${key}`)}
                  newItem={() => newItem(key)}
                  maxItems={spec.max}
                  onChange={(next) => {
                    edit((d) => withItems(d, key, next));
                  }}
                />
              </Section>
            );
          }
          const index = doc.custom_sections.findIndex((s) => customKey(s.id) === key);
          const custom = doc.custom_sections[index];
          if (!custom) return null;
          const title = custom.title || t('untitled');
          return (
            <Section
              key={key}
              value={key}
              title={title}
              hidden={isHidden(doc, key)}
              controls={
                <OrderControls
                  doc={doc}
                  sectionKey={key}
                  title={title}
                  onChange={(d) => {
                    edit(() => d);
                  }}
                />
              }
            >
              <Stack gap="sm">
                <Group align="flex-end" wrap="nowrap">
                  <TextInput
                    style={{ flex: 1 }}
                    label={t('fields.sectionTitle')}
                    required
                    value={custom.title}
                    maxLength={80}
                    error={problems[`custom_sections.${String(index)}.title`] ? t('problems.required') : null}
                    onChange={(e) => {
                      const value = e.currentTarget.value;
                      edit((d) => ({
                        ...d,
                        custom_sections: d.custom_sections.map((s) =>
                          s.id === custom.id ? { ...s, title: value } : s,
                        ),
                      }));
                    }}
                  />
                  <ActionIcon
                    size="lg"
                    variant="subtle"
                    color="red"
                    aria-label={t('actions.removeItem', { item: title })}
                    onClick={() => {
                      edit((d) => removeCustomSection(d, custom.id));
                    }}
                  >
                    <IconTrash size={16} aria-hidden />
                  </ActionIcon>
                </Group>
                <ItemsEditor
                  items={custom.items}
                  specs={customItemFields}
                  path={`custom_sections.${String(index)}.items`}
                  problems={problems}
                  titleOf={(item) => (typeof item['title'] === 'string' ? item['title'] : '')}
                  addLabel={t('add.customItem')}
                  newItem={newCustomItem}
                  maxItems={30}
                  onChange={(next) => {
                    edit((d) => ({
                      ...d,
                      custom_sections: d.custom_sections.map((s) =>
                        s.id === custom.id ? { ...s, items: next as Schemas['CvCustomItem'][] } : s,
                      ),
                    }));
                  }}
                />
              </Stack>
            </Section>
          );
        })}
      </Accordion>
      <Group mt="sm">
        <Button
          variant="default"
          leftSection={<IconPlus size={16} aria-hidden />}
          disabled={doc.custom_sections.length >= 10}
          onClick={() => {
            edit((d) => ({ ...d, custom_sections: [...d.custom_sections, newCustomSection()] }));
          }}
        >
          {t('add.custom')}
        </Button>
      </Group>
    </MonthsProvider>
  );

  const previewHeight = Math.max(480, viewport - 220);
  const preview = <PreviewPane revision={state.revision} pageSize={doc.layout.page_size} height={previewHeight} />;

  return (
    <Stack gap="md">
      <Group justify="space-between" align="center" wrap="wrap" gap="sm">
        <Group gap="sm" align="center">
          <Title order={1}>{t('title')}</Title>
          <StatusLine state={state} hasProblems={hasProblems} />
        </Group>
        <Group gap="xs" wrap="wrap">
          <Downloads flush={flush} compact={!wide} />
          <Button
            variant="default"
            size={wide ? 'sm' : 'xs'}
            leftSection={<IconHistory size={16} aria-hidden />}
            onClick={() => {
              setHistoryOpen(true);
            }}
          >
            {t('actions.history')}
          </Button>
          <Button
            component={Link}
            to="/cv-import"
            variant="default"
            size={wide ? 'sm' : 'xs'}
            leftSection={<IconFileImport size={16} aria-hidden />}
          >
            {t('actions.import')}
          </Button>
          <Button
            component={Link}
            to="/cv-suggestions"
            variant="default"
            size={wide ? 'sm' : 'xs'}
            leftSection={<IconWand size={16} aria-hidden />}
          >
            {t('actions.improve')}
          </Button>
        </Group>
      </Group>
      <Text size="sm">{t('intro')}</Text>

      {state.conflict ? (
        <Alert color="red" variant="light" title={t('conflict.title')}>
          <Stack gap="xs">
            <Text size="sm">{t('conflict.body')}</Text>
            <Group>
              <Button size="xs" color="red" variant="light" onClick={() => void reload()}>
                {t('conflict.reload')}
              </Button>
            </Group>
          </Stack>
        </Alert>
      ) : null}
      {state.error && !state.conflict ? (
        <Stack gap={4}>
          <Text size="sm">{t('saveError')}</Text>
          <ErrorDisplay error={state.error} />
        </Stack>
      ) : null}
      {state.isSample ? (
        <Alert color="accent" variant="light" title={t('sample.title')}>
          <Group justify="space-between" align="center" gap="sm">
            <Text size="sm" style={{ flex: '1 1 20rem' }}>
              {t('sample.body')}
            </Text>
            <Button
              size="xs"
              variant="default"
              onClick={() => {
                edit((d) => emptyDocument(d));
              }}
            >
              {t('sample.startEmpty')}
            </Button>
          </Group>
        </Alert>
      ) : null}

      {wide ? (
        <Grid gap="lg">
          <Grid.Col span={7}>{editor}</Grid.Col>
          <Grid.Col span={5}>
            <div
              style={{
                position: 'sticky',
                top: 'calc(var(--app-shell-header-height, 56px) + var(--cve-topbar-height, 0px) + 16px)',
              }}
            >
              <Title order={2} size="h4" mb="xs">
                {t('preview.title')}
              </Title>
              {preview}
            </div>
          </Grid.Col>
        </Grid>
      ) : (
        <Tabs defaultValue={editTab} keepMounted={false}>
          <Tabs.List aria-label={t('tabs.label')} grow>
            <Tabs.Tab value={editTab}>{t('tabs.edit')}</Tabs.Tab>
            <Tabs.Tab value={previewTab}>{t('tabs.preview')}</Tabs.Tab>
          </Tabs.List>
          <Tabs.Panel value={editTab} pt="md">
            {editor}
          </Tabs.Panel>
          <Tabs.Panel value={previewTab} pt="md">
            {preview}
          </Tabs.Panel>
        </Tabs>
      )}

      <RevisionsDrawer
        opened={historyOpen}
        onClose={() => {
          setHistoryOpen(false);
        }}
        currentRevision={state.revision}
        restoring={restoring}
        restoreError={restore.error}
        onRestore={(id, revision) => void onRestore(id, revision)}
      />
    </Stack>
  );
}

export default function CvEditorPage(): JSX.Element {
  const cv = useMainCv();
  // A new key mounts a fresh editor after a reload (conflict, restore).
  const [generation, setGeneration] = useState(0);
  const reload = useCallback(async () => {
    await cv.refetch();
    setGeneration((g) => g + 1);
  }, [cv]);

  if (cv.isPending) return <LoadingState />;
  if (cv.isError) return <ErrorDisplay error={cv.error} onRetry={() => void cv.refetch()} />;
  const data = cv.data;
  return (
    <Editor
      key={generation}
      initial={initialState(data.document, data.revision, data.is_sample, data.updated_at)}
      reload={reload}
    />
  );
}
