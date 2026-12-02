import { useCallback, useEffect, useRef, type Dispatch } from 'react';
import { isApiError, type ApiError } from '@/shared/api/errors';
import type { EditorAction, EditorState } from './editorReducer';
import { toWire, type CvDocument } from './model';

export interface SaveRequest {
  revision: number;
  document: CvDocument;
}

export interface SaveResult {
  revision: number;
  updated_at: string;
}

export interface AutosaveOptions {
  state: EditorState;
  dispatch: Dispatch<EditorAction>;
  /** PUT /api/v1/cv; rejects with an ApiError. */
  save: (request: SaveRequest) => Promise<SaveResult>;
  /** Whether the document has problems the backend would refuse (then nothing is sent). */
  blocked: boolean;
  /** Pause after the last edit before saving (ms). */
  delay?: number;
}

export const autosaveDelay = 1200;

/**
 * Saves the document a moment after the last edit, one save at a time, with the revision it was
 * loaded or last saved with. A save that answers 409 stops autosave (the editor offers a reload).
 * `flush` saves now and resolves true once nothing is left unsaved (false when it cannot save).
 */
export function useAutosave({ state, dispatch, save, blocked, delay = autosaveDelay }: AutosaveOptions) {
  const stateRef = useRef(state);
  const blockedRef = useRef(blocked);
  const inFlight = useRef<Promise<void> | null>(null);
  // The last saved edit and revision, updated as soon as a save answers (before React renders).
  const saved = useRef({ seq: state.savedSeq, revision: state.revision });
  useEffect(() => {
    stateRef.current = state;
    blockedRef.current = blocked;
    if (!inFlight.current) saved.current = { seq: state.savedSeq, revision: state.revision };
  });

  const saveNow = useCallback((): Promise<void> => {
    if (inFlight.current) return inFlight.current;
    const s = stateRef.current;
    if (s.editSeq === saved.current.seq || s.conflict || s.paused > 0 || blockedRef.current) return Promise.resolve();
    const seq = s.editSeq;
    dispatch({ type: 'saveStart' });
    const run = save({ revision: saved.current.revision, document: toWire(s.doc) })
      .then((result) => {
        saved.current = { seq, revision: result.revision };
        dispatch({ type: 'saveSuccess', seq, revision: result.revision, updatedAt: result.updated_at });
      })
      .catch((error: unknown) => {
        dispatch({
          type: 'saveFailed',
          error: error as ApiError,
          conflict: isApiError(error) && error.statusName === 'CV_REVISION_CONFLICT',
        });
      })
      .finally(() => {
        inFlight.current = null;
      });
    inFlight.current = run;
    return run;
  }, [dispatch, save]);

  // A save a moment after the last edit; a failed save (other than a conflict) waits for the next edit.
  useEffect(() => {
    if (
      state.editSeq === state.savedSeq ||
      state.conflict ||
      state.paused > 0 ||
      blocked ||
      state.savingSeq !== null ||
      state.error
    ) {
      return;
    }
    const timer = setTimeout(() => void saveNow(), delay);
    return () => {
      clearTimeout(timer);
    };
  }, [state, blocked, delay, saveNow]);

  const flush = useCallback(async (): Promise<boolean> => {
    const dirty = () => stateRef.current.editSeq !== saved.current.seq;
    for (let i = 0; i < 3; i++) {
      if (inFlight.current) await inFlight.current;
      if (!dirty()) return true;
      if (stateRef.current.conflict || blockedRef.current) return false;
      await saveNow();
    }
    return !dirty();
  }, [saveNow]);

  return { flush };
}
