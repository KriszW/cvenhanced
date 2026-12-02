import { type InfiniteData, type QueryClient, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { discoverKey, type Listing, type ListingDetail } from './queries';

export type ListingState = Schemas['DiscoverListingState'];
type ListingList = Schemas['DiscoverListingList'];
type ListingStateView = Schemas['DiscoverListingStateView'];

export const SEEN_BATCH = 500;

function patchCached(client: QueryClient, ids: ReadonlySet<string>, patch: <T extends Listing>(item: T) => T) {
  const apply = <T extends Listing>(item: T): T => (ids.has(item.id) ? patch(item) : item);
  client.setQueriesData<InfiniteData<ListingList>>({ queryKey: [...discoverKey, 'list'] }, (data) =>
    data === undefined ? data : { ...data, pages: data.pages.map((page) => ({ ...page, items: page.items.map(apply) })) },
  );
  for (const id of ids) {
    client.setQueryData<ListingDetail>([...discoverKey, 'detail', id], (data) => (data === undefined ? data : apply(data)));
  }
}

function withMark<T extends Listing>(item: T, mark: ListingStateView): T {
  const rest: T = { ...item };
  delete rest.note;
  delete rest.state_set_at;
  return {
    ...rest,
    state: mark.state,
    ...(mark.note === undefined ? {} : { note: mark.note }),
    ...(mark.state_set_at === undefined ? {} : { state_set_at: mark.state_set_at }),
  };
}

export interface SetStateInput {
  id: string;
  state: ListingState;
  note?: string | undefined;
}

/** PUT /api/v1/discover/listings/{id}/state: update saved/applied/dismissed mark and note. */
export function useSetListingState() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, state, note }: SetStateInput) =>
      call(
        api.PUT('/api/v1/discover/listings/{id}/state', {
          params: { path: { id } },
          body: note === undefined || note === '' ? { state } : { state, note },
        }),
      ),
    onSuccess: (data, { id }) => {
      patchCached(client, new Set([id]), (item) => withMark(item, data));
    },
  });
}

/** POST /api/v1/discover/listings/seen: batch-mark discovered listings as seen. */
export function useMarkSeen() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (ids: readonly string[]) => {
      for (let i = 0; i < ids.length; i += SEEN_BATCH) {
        const batch = ids.slice(i, i + SEEN_BATCH);
        await call(api.POST('/api/v1/discover/listings/seen', { body: { ids: [...batch] } }));
      }
    },
    onSuccess: (_data, ids) => {
      patchCached(client, new Set(ids), (item) => ({ ...item, seen: true }));
    },
  });
}

/** POST /api/v1/discover/listings/{id}/track: import a discovered listing into CVEnhanced's tracker. */
export function useTrackDiscoverListing() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => call(api.POST('/api/v1/discover/listings/{id}/track', { params: { path: { id } } })),
    onSuccess: (_data, id) => {
      patchCached(client, new Set([id]), (item) =>
        item.state === 'none' ? { ...item, state: 'saved', seen: true } : { ...item, seen: true },
      );
      void client.invalidateQueries({ queryKey: ['jobs'] });
    },
  });
}
