import type { ApiError } from '@/shared/api/errors';
import type { CvDocument } from './model';

/**
 * The editor's state. The document is edited locally and saved whole (autosave); `editSeq`
 * counts edits and `savedSeq` is the edit the last successful save contained, so an edit made
 * while a save is under way is saved next.
 */
export interface EditorState {
  doc: CvDocument;
  /** The revision the saved document has (0: the sample, nothing saved). */
  revision: number;
  isSample: boolean;
  updatedAt: string | null;
  editSeq: number;
  savedSeq: number;
  /** The edit a save under way contains; null while none is. */
  savingSeq: number | null;
  /** Saves wait while a photo upload or a restore changes the CV on the server. */
  paused: number;
  conflict: boolean;
  error: ApiError | null;
}

export type EditorAction =
  | { type: 'load'; doc: CvDocument; revision: number; isSample: boolean; updatedAt: string | null }
  | { type: 'edit'; update: (doc: CvDocument) => CvDocument }
  | { type: 'saveStart' }
  | { type: 'saveSuccess'; seq: number; revision: number; updatedAt: string }
  | { type: 'saveFailed'; error: ApiError; conflict: boolean }
  | { type: 'pause' }
  | { type: 'resume' }
  | { type: 'photoSaved'; photoId: string | null; revision: number };

export function initialState(
  doc: CvDocument,
  revision: number,
  isSample: boolean,
  updatedAt: string | null,
): EditorState {
  return {
    doc,
    revision,
    isSample,
    updatedAt,
    editSeq: 0,
    savedSeq: 0,
    savingSeq: null,
    paused: 0,
    conflict: false,
    error: null,
  };
}

export function isDirty(s: EditorState): boolean {
  return s.editSeq !== s.savedSeq;
}

export function editorReducer(s: EditorState, a: EditorAction): EditorState {
  switch (a.type) {
    case 'load':
      return initialState(a.doc, a.revision, a.isSample, a.updatedAt);
    case 'edit': {
      const doc = a.update(s.doc);
      if (doc === s.doc) return s;
      return { ...s, doc, editSeq: s.editSeq + 1, error: null };
    }
    case 'saveStart':
      return { ...s, savingSeq: s.editSeq };
    case 'saveSuccess':
      return {
        ...s,
        revision: a.revision,
        updatedAt: a.updatedAt,
        isSample: false,
        savedSeq: a.seq,
        savingSeq: null,
        error: null,
      };
    case 'saveFailed':
      return { ...s, savingSeq: null, error: a.error, conflict: s.conflict || a.conflict };
    case 'pause':
      return { ...s, paused: s.paused + 1 };
    case 'resume':
      return { ...s, paused: Math.max(0, s.paused - 1) };
    case 'photoSaved':
      // The server changed the CV: the photo id and the revision. Local edits stay and are saved
      // on top of the new revision.
      return {
        ...s,
        revision: a.revision,
        isSample: false,
        doc: {
          ...s.doc,
          basics: { ...s.doc.basics, ...(a.photoId ? { photo_id: a.photoId } : { photo_id: undefined }) },
          layout: { ...s.doc.layout, photo_visible: a.photoId ? true : s.doc.layout.photo_visible },
        },
      };
  }
}

export type SaveStatus = 'saved' | 'saving' | 'pending' | 'invalid' | 'conflict' | 'error' | 'sample';

/** What the status line shows. */
export function saveStatus(s: EditorState, hasProblems: boolean): SaveStatus {
  if (s.conflict) return 'conflict';
  if (s.savingSeq !== null) return 'saving';
  if (isDirty(s)) {
    if (hasProblems) return 'invalid';
    if (s.error) return 'error';
    return 'pending';
  }
  if (s.isSample) return 'sample';
  return 'saved';
}
