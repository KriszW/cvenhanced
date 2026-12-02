import { Button, Card, Divider, Group, Radio, Stack, Text, TextInput } from '@mantine/core';
import { IconPlus } from '@tabler/icons-react';
import { useState, type SyntheticEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { PageHeader } from '@/shared/ui/PageHeader';
import { CvImport } from './CvImport';
import { useSaveSearchProfile } from './mutations';
import { useSearchProfile, type SearchTerm, type SearchTermKind } from './queries';
import classes from './SearchProfilePage.module.css';
import { TermGroup } from './TermGroup';
import { addSuggestions, addTerm, MAX_TERM_LENGTH, MAX_TERMS, removeTerm, sameTerms, toggleKind, type AddResult } from './terms';

export default function SearchProfilePage() {
  const { t } = useTranslation('search-profile');
  const profile = useSearchProfile();

  return (
    <Stack gap="lg">
      <PageHeader title={t('title')} description={t('description')} />
      {profile.isPending ? <LoadingState /> : null}
      {profile.isError ? <ErrorDisplay error={profile.error} onRetry={() => void profile.refetch()} /> : null}
      {profile.isSuccess ? <Editor stored={profile.data.terms} /> : null}
    </Stack>
  );
}

type AddError = Exclude<AddResult, { ok: true }>['reason'];

const termKinds: readonly SearchTermKind[] = ['role', 'skill'];

function Editor({ stored }: { stored: readonly SearchTerm[] }) {
  const { t } = useTranslation('search-profile');
  const save = useSaveSearchProfile();
  const [draft, setDraft] = useState<SearchTerm[] | null>(null);
  const [text, setText] = useState('');
  const [kind, setKind] = useState<SearchTermKind>('role');
  const [addError, setAddError] = useState<AddError | null>(null);
  const terms = draft ?? stored;
  const dirty = draft !== null && !sameTerms(draft, stored);

  const edit = (next: SearchTerm[]) => {
    setDraft(next);
    save.reset();
  };

  const add = (event: SyntheticEvent) => {
    event.preventDefault();
    const result = addTerm(terms, text, kind);
    if (!result.ok) {
      setAddError(result.reason === 'empty' ? null : result.reason);
      return;
    }
    setAddError(null);
    setText('');
    edit(result.terms);
  };

  const addErrorText =
    addError === 'duplicate'
      ? t('add.duplicate')
      : addError === 'tooLong'
        ? t('add.tooLong', { max: MAX_TERM_LENGTH })
        : addError === 'full'
          ? t('add.full', { max: MAX_TERMS })
          : null;

  return (
    <div className={classes['layout']}>
      <Card withBorder>
        <Stack gap="lg">
          <Text size="sm" c="dimmed" data-testid="term-count">
            {t('terms.count', { count: terms.length, max: MAX_TERMS })}
          </Text>
          <TermGroup
            kind="role"
            terms={terms}
            onRemove={(i) => {
              edit(removeTerm(terms, i));
            }}
            onToggle={(i) => {
              edit(toggleKind(terms, i));
            }}
          />
          <TermGroup
            kind="skill"
            terms={terms}
            onRemove={(i) => {
              edit(removeTerm(terms, i));
            }}
            onToggle={(i) => {
              edit(toggleKind(terms, i));
            }}
          />
          <Divider />
          <form onSubmit={add}>
            <Stack gap="xs">
              <Group align="flex-end" gap="sm">
                <TextInput
                  label={t('add.label')}
                  placeholder={t('add.placeholder')}
                  value={text}
                  maxLength={MAX_TERM_LENGTH + 1}
                  error={addErrorText}
                  onChange={(event) => {
                    setText(event.currentTarget.value);
                    setAddError(null);
                  }}
                  className={classes['addInput']}
                />
                <Button type="submit" variant="default" leftSection={<IconPlus size={16} aria-hidden />}>
                  {t('add.submit')}
                </Button>
              </Group>
              <Radio.Group
                label={t('add.kind')}
                value={kind}
                onChange={(value) => {
                  setKind(value === 'skill' ? 'skill' : 'role');
                }}
              >
                <Group gap="md" mt={4}>
                  {termKinds.map((k) => (
                    <Radio key={k} value={k} label={t(`add.${k}`)} />
                  ))}
                </Group>
              </Radio.Group>
            </Stack>
          </form>
          <Divider />
          <Group gap="sm">
            <Button
              disabled={!dirty}
              loading={save.isPending}
              onClick={() => {
                save.mutate(terms, {
                  onSuccess: () => {
                    setDraft(null);
                  },
                });
              }}
            >
              {t('save.submit')}
            </Button>
            <Button
              variant="subtle"
              disabled={!dirty || save.isPending}
              onClick={() => {
                setDraft(null);
                setAddError(null);
              }}
            >
              {t('save.reset')}
            </Button>
            {dirty ? (
              <Text size="sm" data-testid="unsaved">
                {t('save.unsaved')}
              </Text>
            ) : null}
            {save.isSuccess && !dirty ? (
              <Text size="sm" role="status" data-testid="saved">
                {t('save.saved')}
              </Text>
            ) : null}
          </Group>
          {save.isError ? <ErrorDisplay error={save.error} /> : null}
        </Stack>
      </Card>

      <Card withBorder>
        <CvImport
          terms={terms}
          onAdd={(chosen) => {
            const result = addSuggestions(terms, chosen);
            if (result.added > 0) edit(result.terms);
            return result.added;
          }}
        />
      </Card>
    </div>
  );
}
