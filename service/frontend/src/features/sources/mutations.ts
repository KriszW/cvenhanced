import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { sourcesKey } from './queries';

export type SourceUpdate = Schemas['SourceUpdate'];

/** PATCH /api/v1/sources/{key}: toggle a source or update its schedule interval. */
export function useUpdateSource(key: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (update: SourceUpdate) => call(api.PATCH('/api/v1/sources/{key}', { params: { path: { key } }, body: update })),
    onSettled: () => client.invalidateQueries({ queryKey: sourcesKey }),
  });
}

/** POST /api/v1/sources/{key}/runs: queue an immediate scrape run. */
export function useRequestRun(key: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/sources/{key}/runs', { params: { path: { key } } })),
    onSettled: () => client.invalidateQueries({ queryKey: sourcesKey }),
  });
}
