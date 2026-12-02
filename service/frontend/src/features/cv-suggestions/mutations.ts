import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import type { Locale } from '@/shared/i18n';
import { cvKey, suggestionsKey } from './queries';

/** POST /api/v1/cv/suggestions: a new analysis of the main CV as it is now. */
export function useRunAnalysis() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (locale: Locale) => call(api.POST('/api/v1/cv/suggestions', { body: { locale } })),
    onSuccess: (run) => {
      queryClient.setQueryData([...suggestionsKey, 'latest'], run);
    },
  });
}

export interface AcceptRequest {
  run: string;
  n: number;
  text: string;
  revision: number;
}

/** POST …/items/{n}/accept; the main CV's queries load again (the editor's too). */
export function useAcceptSuggestion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ run, n, text, revision }: AcceptRequest) =>
      call(api.POST('/api/v1/cv/suggestions/{id}/items/{n}/accept', { params: { path: { id: run, n } }, body: { text, revision } })),
    onSettled: async () => {
      queryClient.removeQueries({ queryKey: cvKey, type: 'inactive' });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: cvKey }),
        queryClient.invalidateQueries({ queryKey: suggestionsKey }),
      ]);
    },
  });
}

/** POST …/items/{n}/dismiss. */
export function useDismissSuggestion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ run, n }: { run: string; n: number }) =>
      call(api.POST('/api/v1/cv/suggestions/{id}/items/{n}/dismiss', { params: { path: { id: run, n } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: suggestionsKey }),
  });
}
