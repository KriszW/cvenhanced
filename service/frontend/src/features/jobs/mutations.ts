import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { listingsKey, type ListingStatus } from './queries';

function useInvalidateListings() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: listingsKey });
}

/** POST /api/v1/jobs/listings/manual: the "Add listing" form. */
export function useCreateManualListing() {
  const invalidate = useInvalidateListings();
  return useMutation({
    mutationFn: (body: Schemas['ManualListing']) => call(api.POST('/api/v1/jobs/listings/manual', { body })),
    onSuccess: invalidate,
  });
}

/** PATCH /api/v1/jobs/listings/{id}: fields, notes, deadline. */
export function useUpdateListing(id: string) {
  const invalidate = useInvalidateListings();
  return useMutation({
    mutationFn: (body: Schemas['UpdateListing']) =>
      call(api.PATCH('/api/v1/jobs/listings/{id}', { params: { path: { id } }, body })),
    onSuccess: invalidate,
  });
}

export interface StatusChange {
  id: string;
  status: ListingStatus;
  /** RFC 3339; left out: now. */
  at?: string;
  restore?: boolean;
}

/** POST /api/v1/jobs/listings/{id}/status: a move in the tracker. */
export function useChangeStatus() {
  const invalidate = useInvalidateListings();
  return useMutation({
    mutationFn: ({ id, restore = false, ...body }: StatusChange) =>
      call(api.POST('/api/v1/jobs/listings/{id}/status', { params: { path: { id } }, body: { ...body, restore } })),
    onSuccess: invalidate,
  });
}

/** POST /api/v1/jobs/listings/{id}/refine: the AI reads the stored text again. */
export function useRefineListing(id: string) {
  const invalidate = useInvalidateListings();
  return useMutation({
    mutationFn: () => call(api.POST('/api/v1/jobs/listings/{id}/refine', { params: { path: { id } } })),
    onSuccess: invalidate,
  });
}

/**
 * POST /api/v1/jobs/extract: the AI reads a pasted listing. It stores nothing (a POST only because
 * the text is too large for a GET), so it is a mutation without cache effects.
 */
export function useExtractListing() {
  return useMutation({
    mutationFn: (body: Schemas['ListingExtractRequest']) => call(api.POST('/api/v1/jobs/extract', { body })),
  });
}
