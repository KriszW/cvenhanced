import { Button, Group, Select, Stack, TagsInput, Textarea } from '@mantine/core';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppModal } from '@/shared/ui/AppModal';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import { useLanguageName } from './hooks';
import { answerLanguages, draftOf, draftProblems, draftToWire, emptyDraft, maxAnswer, maxQuestion, type AnswerDraft, type DraftProblem } from './model';
import { useCreateAnswer, useUpdateAnswer } from './mutations';
import type { Answer } from './queries';

const anyLanguage = 'any';

/** The dialog that adds an answer, or edits one (`answer` set). */
export function AnswerForm({ answer, opened, onClose }: { answer: Answer | null; opened: boolean; onClose: () => void }) {
  const { t } = useTranslation('answers');
  const { t: tc } = useTranslation();
  const languageName = useLanguageName();
  const [draft, setDraft] = useState<AnswerDraft>(() => (answer ? draftOf(answer) : emptyDraft()));
  const [touched, setTouched] = useState(false);
  const create = useCreateAnswer();
  const update = useUpdateAnswer();
  const saving = create.isPending || update.isPending;
  const error = create.error ?? update.error;
  const problems = useMemo(() => draftProblems(draft), [draft]);
  const problemText = (p: DraftProblem | undefined) => {
    if (!touched || !p) return null;
    return p.key === 'required' ? t('form.required') : t(`form.${p.key}`, { max: p.max });
  };
  const set = (patch: Partial<AnswerDraft>) => {
    setDraft((prev) => ({ ...prev, ...patch }));
  };
  const languages = useMemo(() => {
    const tags: string[] = [...answerLanguages];
    if (draft.language && !tags.includes(draft.language)) tags.push(draft.language);
    return [{ value: anyLanguage, label: t('form.anyLanguage') }, ...tags.map((tag) => ({ value: tag, label: languageName(tag) }))];
  }, [draft.language, languageName, t]);

  const submit = () => {
    setTouched(true);
    if (Object.keys(problems).length > 0) return;
    const body = draftToWire(draft);
    const done = () => {
      notify({ message: t('form.saved') });
      onClose();
    };
    if (answer) update.mutate({ id: answer.id, body }, { onSuccess: done });
    else create.mutate(body, { onSuccess: done });
  };

  return (
    <AppModal opened={opened} onClose={onClose} title={answer ? t('form.editTitle') : t('form.addTitle')} size="lg" closeOnClickOutside={false}>
      <form
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <Stack gap="sm">
          <Textarea
            label={t('form.question')}
            description={t('form.questionHelp')}
            required
            autosize
            minRows={1}
            maxRows={4}
            maxLength={maxQuestion}
            value={draft.question}
            error={problemText(problems.question)}
            onChange={(event) => {
              set({ question: event.currentTarget.value });
            }}
          />
          <Textarea
            label={t('form.answer')}
            required
            autosize
            minRows={4}
            maxRows={12}
            maxLength={maxAnswer}
            value={draft.answer}
            error={problemText(problems.answer)}
            onChange={(event) => {
              set({ answer: event.currentTarget.value });
            }}
          />
          <Select
            label={t('form.language')}
            description={t('form.languageHelp')}
            data={languages}
            value={draft.language || anyLanguage}
            allowDeselect={false}
            onChange={(value) => {
              set({ language: !value || value === anyLanguage ? '' : value });
            }}
          />
          <TagsInput
            label={t('form.tags')}
            description={t('form.tagsHelp')}
            value={draft.tags}
            error={problemText(problems.tags)}
            onChange={(tags) => {
              set({ tags });
            }}
          />
          {error ? <ErrorDisplay error={error} /> : null}
          <Group justify="flex-end" gap="sm">
            <Button variant="default" onClick={onClose}>
              {tc('actions.cancel')}
            </Button>
            <Button type="submit" loading={saving}>
              {t('form.save')}
            </Button>
          </Group>
        </Stack>
      </form>
    </AppModal>
  );
}
