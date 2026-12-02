import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import { searchProfileKey, type SearchTerm } from './queries';

/** The largest CV file the backend reads (5 MB); larger files are refused before sending. */
export const MAX_CV_BYTES = 5 * 1024 * 1024;

/** PUT /api/v1/search-profile: replace the search terms; returns the stored profile. */
export function useSaveSearchProfile() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (terms: readonly SearchTerm[]) =>
      call(api.PUT('/api/v1/search-profile', { body: { terms: [...terms] } })),
    onSuccess: (profile) => {
      client.setQueryData(searchProfileKey, profile);
    },
  });
}

/** POST /api/v1/search-profile/cv-suggestions: extract roles and skills from an uploaded CV file. */
export function useCvSuggestions() {
  return useMutation({
    mutationFn: (file: File) =>
      call(
        api.POST('/api/v1/search-profile/cv-suggestions', {
          body: { file: file as unknown as string },
          bodySerializer: () => {
            const form = new FormData();
            form.append('file', file);
            return form;
          },
        }),
      ),
  });
}
