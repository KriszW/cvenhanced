import { Alert, Button, Checkbox, Divider, FileButton, Group, Stack, Text, ThemeIcon, Title } from '@mantine/core';
import { IconFileUpload, IconLock, IconSparkles } from '@tabler/icons-react';
import { useState, type DragEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { MAX_CV_BYTES, useCvSuggestions } from './mutations';
import { useMainCvSuggestions, type CvSuggestion, type CvSuggestions, type SearchTerm, type SearchTermKind } from './queries';
import classes from './SearchProfilePage.module.css';
import { isPresent } from './terms';

const ACCEPT =
  '.pdf,.docx,.txt,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document,text/plain';

interface CvImportProps {
  terms: readonly SearchTerm[];
  onAdd: (chosen: SearchTerm[]) => number;
}

const key = (kind: SearchTermKind, term: string) => `${kind}:${term}`;

type SuggestionSource = 'none' | 'upload' | 'mainCv';

/**
 * Search-term suggestions from either the owner's stored Main CV (one click, no re-upload) or a
 * dropped/chosen PDF, DOCX or text CV. Nothing is saved until the user adds selected terms and Saves.
 */
export function CvImport({ terms, onAdd }: CvImportProps) {
  const { t } = useTranslation('search-profile');
  const upload = useCvSuggestions();
  const mainCv = useMainCvSuggestions();
  const [source, setSource] = useState<SuggestionSource>('none');
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [tooLarge, setTooLarge] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [added, setAdded] = useState<number | null>(null);

  const selectFresh = (data: CvSuggestions) => {
    const fresh = [
      ...data.roles.filter((s) => !isPresent(terms, s)).map((s) => key('role', s.term)),
      ...data.skills.filter((s) => !isPresent(terms, s)).map((s) => key('skill', s.term)),
    ];
    setSelected(new Set(fresh));
  };

  const readFile = (file: File | null) => {
    if (file === null) return;
    setAdded(null);
    upload.reset();
    if (file.size > MAX_CV_BYTES) {
      setTooLarge(true);
      setSource('none');
      return;
    }
    setTooLarge(false);
    setSource('upload');
    upload.mutate(file, {
      onSuccess: (data) => {
        selectFresh(data);
      },
    });
  };

  const suggestFromMainCv = () => {
    setAdded(null);
    setTooLarge(false);
    upload.reset();
    setSource('mainCv');
    void mainCv.refetch().then((res) => {
      if (res.data !== undefined) selectFresh(res.data);
    });
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    setDragging(false);
    readFile(event.dataTransfer.files.item(0));
  };

  const dismiss = () => {
    setSource('none');
    upload.reset();
  };

  const addSelected = (data: CvSuggestions) => {
    const chosen: SearchTerm[] = [
      ...data.roles.filter((s) => selected.has(key('role', s.term))).map((s) => ({ term: s.term, kind: 'role' as const })),
      ...data.skills.filter((s) => selected.has(key('skill', s.term))).map((s) => ({ term: s.term, kind: 'skill' as const })),
    ];
    setAdded(onAdd(chosen));
    dismiss();
  };

  const activeData = source === 'upload' ? upload.data : source === 'mainCv' && mainCv.isSuccess ? mainCv.data : undefined;
  const activeError = source === 'upload' ? upload.error : source === 'mainCv' ? mainCv.error : null;
  const isLoading = upload.isPending || (source === 'mainCv' && mainCv.isFetching);
  const missingMainCv =
    source === 'mainCv' && isApiError(activeError) && activeError.statusName === 'DISCOVER_MAIN_CV_MISSING';

  const chosenCount =
    activeData === undefined
      ? 0
      : [...activeData.roles.map((s) => key('role', s.term)), ...activeData.skills.map((s) => key('skill', s.term))].filter(
          (k) => selected.has(k),
        ).length;

  return (
    <Stack gap="sm">
      <Title order={2} size="h3">
        {t('cv.title')}
      </Title>
      <Group gap="xs" wrap="nowrap" className={classes['privacy']}>
        <IconLock size={16} aria-hidden className={classes['privacyIcon']} />
        <Text size="sm" data-testid="cv-privacy">
          {t('cv.privacy')}
        </Text>
      </Group>

      <Group gap="sm" align="center" wrap="wrap">
        <Button
          variant="light"
          leftSection={<IconSparkles size={16} aria-hidden />}
          loading={source === 'mainCv' && mainCv.isFetching}
          onClick={suggestFromMainCv}
          data-testid="suggest-from-main-cv"
        >
          {t('cv.fromMainCv')}
        </Button>
      </Group>

      <Divider label={t('cv.orUpload')} labelPosition="center" />

      <div
        className={classes['dropzone']}
        data-dragging={dragging || undefined}
        role="group"
        aria-label={t('cv.dropLabel')}
        data-testid="cv-dropzone"
        onDragOver={(event) => {
          event.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => {
          setDragging(false);
        }}
        onDrop={onDrop}
      >
        <Stack gap="sm" align="center">
          <ThemeIcon variant="light" size="xl" radius="xl" aria-hidden>
            <IconFileUpload size={22} aria-hidden />
          </ThemeIcon>
          <Text size="sm" ta="center" visibleFrom="sm">
            {t('cv.drop')}
          </Text>
          <FileButton onChange={readFile} accept={ACCEPT}>
            {(props) => (
              <Button
                {...props}
                variant="default"
                leftSection={<IconFileUpload size={16} aria-hidden />}
                loading={upload.isPending}
              >
                {t('cv.choose')}
              </Button>
            )}
          </FileButton>
        </Stack>
      </div>

      {isLoading ? <LoadingState /> : null}
      {tooLarge ? (
        <Alert color="red" variant="light" role="alert">
          {t('cv.tooLarge')}
        </Alert>
      ) : null}
      {missingMainCv ? (
        <Alert color="accent" variant="light" title={t('cv.mainCvMissingTitle')} data-testid="main-cv-missing">
          <Stack gap="xs">
            <Text size="sm">{t('cv.mainCvMissingBody')}</Text>
            <Group>
              <Button component={Link} to="/cv" size="xs" variant="light">
                {t('cv.openMainCv')}
              </Button>
            </Group>
          </Stack>
        </Alert>
      ) : activeError ? (
        <ErrorDisplay error={activeError} />
      ) : null}
      {added !== null ? (
        <Text role="status" data-testid="cv-added">
          {t('cv.added', { count: added })}
        </Text>
      ) : null}

      {activeData !== undefined && !isLoading
        ? activeData.roles.length === 0 && activeData.skills.length === 0
          ? <Text>{t('cv.nothing')}</Text>
          : (
            <Stack gap="md" data-testid="cv-suggestions">
              <SuggestionGroup
                title={t('cv.roles')}
                kind="role"
                items={activeData.roles}
                terms={terms}
                selected={selected}
                onChange={setSelected}
              />
              <SuggestionGroup
                title={t('cv.skills')}
                kind="skill"
                items={activeData.skills}
                terms={terms}
                selected={selected}
                onChange={setSelected}
              />
              <Group>
                <Button
                  disabled={chosenCount === 0}
                  onClick={() => {
                    addSelected(activeData);
                  }}
                >
                  {t('cv.addSelected', { count: chosenCount })}
                </Button>
                <Button variant="subtle" onClick={dismiss}>
                  {t('cv.dismiss')}
                </Button>
              </Group>
            </Stack>
          )
        : null}
    </Stack>
  );
}

interface SuggestionGroupProps {
  title: string;
  kind: SearchTermKind;
  items: readonly CvSuggestion[];
  terms: readonly SearchTerm[];
  selected: ReadonlySet<string>;
  onChange: (next: ReadonlySet<string>) => void;
}

function SuggestionGroup({ title, kind, items, terms, selected, onChange }: SuggestionGroupProps) {
  const { t } = useTranslation('search-profile');
  if (items.length === 0) return null;
  return (
    <Checkbox.Group
      label={title}
      value={[...selected].filter((k) => k.startsWith(`${kind}:`))}
      onChange={(values) => {
        const next = new Set([...selected].filter((k) => !k.startsWith(`${kind}:`)));
        for (const v of values) next.add(v);
        onChange(next);
      }}
    >
      <Stack gap={6} mt="xs">
        {items.map((s) => {
          const present = isPresent(terms, s);
          return (
            <Checkbox
              key={s.term}
              value={key(kind, s.term)}
              label={s.term}
              description={present ? t('cv.mentionedInList', { count: s.count }) : t('cv.mentioned', { count: s.count })}
              disabled={present}
            />
          );
        })}
      </Stack>
    </Checkbox.Group>
  );
}
