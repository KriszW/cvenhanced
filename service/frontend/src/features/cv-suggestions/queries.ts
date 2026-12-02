import { useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { isApiError } from '@/shared/api/errors';

export type Run = Schemas['CvSuggestionRun'];
export type Suggestion = Schemas['CvSuggestion'];
export type CvDocument = Schemas['CvDocument'];

/** Every query of the feature starts with this key. */
export const suggestionsKey = ['candidate', 'suggestions'] as const;
/** The main CV's queries share this prefix (the CV editor's among them). */
export const cvKey = ['candidate', 'cv'] as const;
/** How often a pending analysis is asked for. */
export const pollMs = 1500;

/**
 * GET /api/v1/cv/suggestions/latest: the latest analysis, null before the first; asked again every
 * pollMs while the AI is working.
 */
export function useLatestRun() {
  return useQuery({
    queryKey: [...suggestionsKey, 'latest'],
    queryFn: async (): Promise<Run | null> => {
      try {
        return await call(api.GET('/api/v1/cv/suggestions/latest'));
      } catch (e) {
        if (isApiError(e) && e.statusName === 'CV_SUGGESTIONS_NOT_FOUND') return null;
        throw e;
      }
    },
    refetchInterval: (query) => (query.state.data?.status === 'pending' ? pollMs : false),
  });
}

/** GET /api/v1/cv: the main CV the suggestions are about (and whose revision an accept names). */
export function useCurrentCv() {
  return useQuery({
    queryKey: [...cvKey, 'suggestions-current'],
    queryFn: () => call(api.GET('/api/v1/cv')),
  });
}
