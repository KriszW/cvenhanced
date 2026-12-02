import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { prepKey, tailoringKey } from './queries';

function useInvalidate() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: tailoringKey });
}

/** POST /api/v1/tailorings: start tailoring the main CV to a listing (answers at once). */
export function useCreateTailoring() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (body: Schemas['CreateTailoring']) => call(api.POST('/api/v1/tailorings', { body })),
    onSuccess: invalidate,
  });
}

/** POST /api/v1/tailorings/{id}/retry: run a failed tailoring again. */
export function useRetryTailoring(id: string) {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/tailorings/{id}/retry', { params: { path: { id } } })),
    onSuccess: invalidate,
  });
}

/** PUT /api/v1/tailorings/{id}/document: the owner's edits (409 when stale). */
export function useSaveDocument(id: string) {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (body: Schemas['SaveTailoredDocument']) =>
      call(api.PUT('/api/v1/tailorings/{id}/document', { params: { path: { id } }, body })),
    onSuccess: invalidate,
  });
}

/** POST /api/v1/tailorings/{id}/cover-letter: write a cover letter. */
export function useCreateCoverLetter(id: string) {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (body: Schemas['CreateCoverLetter']) =>
      call(api.POST('/api/v1/tailorings/{id}/cover-letter', { params: { path: { id } }, body })),
    onSuccess: invalidate,
  });
}

/** PUT /api/v1/tailorings/{id}/cover-letter: the owner's edits of the letter (409 when stale). */
export function useSaveCoverLetter(id: string) {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (body: Schemas['SaveCoverLetter']) =>
      call(api.PUT('/api/v1/tailorings/{id}/cover-letter', { params: { path: { id } }, body })),
    onSuccess: invalidate,
  });
}

/** POST /api/v1/tailorings/{id}/interview-prep: write a new interview preparation. */
export function useCreateInterviewPrep(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['CreateInterviewPrep']) =>
      call(api.POST('/api/v1/tailorings/{id}/interview-prep', { params: { path: { id } }, body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: prepKey(id) }),
  });
}

/** PUT …/interview-prep/questions/{question_id}/notes: the owner's notes and answer draft on a question. */
export function useSavePrepNotes(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ questionId, body }: { questionId: string; body: Schemas['SaveInterviewPrepNotes'] }) =>
      call(
        api.PUT('/api/v1/tailorings/{id}/interview-prep/questions/{question_id}/notes', {
          params: { path: { id, question_id: questionId } },
          body,
        }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: prepKey(id) }),
  });
}

/** PUT …/interview-prep/checklist: which checklist entries the owner ticked. */
export function useSavePrepChecklist(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['SaveInterviewPrepChecklist']) =>
      call(api.PUT('/api/v1/tailorings/{id}/interview-prep/checklist', { params: { path: { id } }, body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: prepKey(id) }),
  });
}