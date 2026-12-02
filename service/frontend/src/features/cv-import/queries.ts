import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';

export type CvImport = Schemas['CvImport'];
export type CvDocument = Schemas['CvDocument'];
export type ImportFlag = Schemas['CvImportFlag'];

/** Every query of the feature starts with this key. */
export const importsKey = ['candidate', 'imports'] as const;
/**
 * The main CV's queries share this prefix (the CV editor's among them); applying an import drops
 * them all, so every page loads the CV again.
 */
export const cvKey = ['candidate', 'cv'] as const;
export const importsPageSize = 20;
/** How often a pending import is asked for. */
export const pollMs = 1500;

/** GET /api/v1/cv/imports: the owner's imports, newest first, a page at a time. */
export function useImports() {
  return useInfiniteQuery({
    queryKey: [...importsKey, 'list'],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/cv/imports', {
          params: { query: pageParam ? { limit: importsPageSize, before: pageParam } : { limit: importsPageSize } },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
  });
}

/** GET /api/v1/cv/imports/{id}, asked again every pollMs while the AI is reading it. */
export function useImport(id: string) {
  return useQuery({
    queryKey: [...importsKey, 'detail', id],
    queryFn: () => call(api.GET('/api/v1/cv/imports/{id}', { params: { path: { id } } })),
    refetchInterval: (query) => (query.state.data?.status === 'pending' ? pollMs : false),
  });
}

/** GET /api/v1/cv: the main CV the review compares with (and whose revision an apply names). */
export function useCurrentCv() {
  return useQuery({
    queryKey: [...cvKey, 'import-current'],
    queryFn: () => call(api.GET('/api/v1/cv')),
  });
}
