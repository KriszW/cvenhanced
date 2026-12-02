import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { cvKey, importsKey } from './queries';

/** POST /api/v1/cv/imports (multipart, field "file"). */
export function useUploadImport() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (file: File) =>
      call(
        api.POST('/api/v1/cv/imports', {
          // openapi-fetch sends FormData as multipart with its own boundary.
          body: { file: file as unknown as string },
          bodySerializer: (body) => {
            const form = new FormData();
            form.append('file', body.file as unknown as Blob);
            return form;
          },
        }),
      ),
    onSuccess: (created) => {
      queryClient.setQueryData([...importsKey, 'detail', created.id], created);
      return queryClient.invalidateQueries({ queryKey: [...importsKey, 'list'] });
    },
  });
}

export interface ApplyRequest {
  id: string;
  mode: Schemas['CvImportMode'];
  revision: number;
}

/** POST /api/v1/cv/imports/{id}/apply; every page then loads the main CV again. */
export function useApplyImport() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, mode, revision }: ApplyRequest) =>
      call(api.POST('/api/v1/cv/imports/{id}/apply', { params: { path: { id } }, body: { mode, revision } })),
    onSuccess: async () => {
      queryClient.removeQueries({ queryKey: cvKey });
      await queryClient.invalidateQueries({ queryKey: importsKey });
    },
  });
}

/** POST /api/v1/cv/imports/{id}/discard. */
export function useDiscardImport() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => call(api.POST('/api/v1/cv/imports/{id}/discard', { params: { path: { id } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: importsKey }),
  });
}
