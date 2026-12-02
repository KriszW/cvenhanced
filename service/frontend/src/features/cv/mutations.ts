import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import { cvQueryKey, cvRevisionsQueryKey } from './queries';
import type { SaveRequest } from './useAutosave';

/** PUT /api/v1/cv: the whole document with the revision it was loaded with (409 when stale). */
export function useSaveCv() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: SaveRequest) => call(api.PUT('/api/v1/cv', { body: request })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: cvRevisionsQueryKey }),
  });
}

/** PUT /api/v1/cv/photo (multipart, field "file"). */
export function useUploadCvPhoto() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (file: File) =>
      call(
        api.PUT('/api/v1/cv/photo', {
          // openapi-fetch sends FormData as multipart with its own boundary.
          body: { file: file as unknown as string },
          bodySerializer: (body) => {
            const form = new FormData();
            form.append('file', body.file as unknown as Blob);
            return form;
          },
        }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: cvRevisionsQueryKey }),
  });
}

/** DELETE /api/v1/cv/photo. */
export function useDeleteCvPhoto() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => call(api.DELETE('/api/v1/cv/photo')),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: cvRevisionsQueryKey }),
  });
}

/** POST /api/v1/cv/revisions/{id}/restore; the editor then loads the CV again. */
export function useRestoreCvRevision() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => call(api.POST('/api/v1/cv/revisions/{id}/restore', { params: { path: { id } } })),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: cvRevisionsQueryKey });
      await queryClient.refetchQueries({ queryKey: cvQueryKey, exact: true });
    },
  });
}
