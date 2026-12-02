import { Stack, Text, Textarea } from '@mantine/core';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSavePrepNotes } from '../mutations';

/** Pause after the last keystroke before the notes are saved (ms). */
export const notesAutosaveMs = 1200;

interface NotesState {
  notes: string;
  draft: string;
  /** Edits made and saved so far; a save in flight; the edit whose save failed. */
  editSeq: number;
  savedSeq: number;
  saving: boolean;
  failedSeq: number | null;
}

/**
 * The owner's notes and answer draft on one question, saved a moment after the last change (and
 * when a field loses focus), one save at a time. The owner's text is theirs: never checked.
 */
export function PrepNotes({
  tailoringId,
  questionId,
  notes,
  answerDraft,
}: {
  tailoringId: string;
  questionId: string;
  notes: string;
  answerDraft: string;
}) {
  const { t } = useTranslation('tailoring');
  const { mutateAsync } = useSavePrepNotes(tailoringId);
  const [state, setState] = useState<NotesState>({ notes, draft: answerDraft, editSeq: 0, savedSeq: 0, saving: false, failedSeq: null });
  const stateRef = useRef(state);
  useEffect(() => {
    stateRef.current = state;
  });

  const saveNow = useCallback(() => {
    const s = stateRef.current;
    if (s.saving || s.editSeq === s.savedSeq) return;
    const seq = s.editSeq;
    stateRef.current = { ...s, saving: true };
    setState((p) => ({ ...p, saving: true }));
    mutateAsync({ questionId, body: { notes: s.notes, answer_draft: s.draft } })
      .then(() => {
        setState((p) => ({ ...p, saving: false, savedSeq: seq, failedSeq: null }));
      })
      .catch(() => {
        setState((p) => ({ ...p, saving: false, failedSeq: seq }));
      });
  }, [mutateAsync, questionId]);

  useEffect(() => {
    if (state.editSeq === state.savedSeq || state.saving || state.failedSeq === state.editSeq) return;
    const timer = setTimeout(saveNow, notesAutosaveMs);
    return () => {
      clearTimeout(timer);
    };
  }, [state, saveNow]);

  // Leaving the question (practice mode, another tab) saves what is left.
  useEffect(() => saveNow, [saveNow]);

  const status = state.saving
    ? 'saving'
    : state.failedSeq === state.editSeq
      ? 'failed'
      : state.editSeq !== state.savedSeq
        ? 'unsaved'
        : 'saved';
  return (
    <Stack gap="xs">
      <Textarea
        label={t('prep.notes')}
        value={state.notes}
        autosize
        minRows={2}
        maxRows={10}
        maxLength={10000}
        onChange={(e) => {
          const notes = e.currentTarget.value;
          setState((p) => ({ ...p, notes, editSeq: p.editSeq + 1 }));
        }}
        onBlur={saveNow}
      />
      <Textarea
        label={t('prep.answerDraft')}
        value={state.draft}
        autosize
        minRows={3}
        maxRows={14}
        maxLength={10000}
        onChange={(e) => {
          const draft = e.currentTarget.value;
          setState((p) => ({ ...p, draft, editSeq: p.editSeq + 1 }));
        }}
        onBlur={saveNow}
      />
      <Text size="xs" c={status === 'failed' ? 'red' : 'dimmed'} role="status" aria-live="polite">
        {t(`prep.notesStatus.${status}`)}
      </Text>
    </Stack>
  );
}
