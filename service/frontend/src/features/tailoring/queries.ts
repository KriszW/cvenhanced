import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import { filenameFrom, isWorking, type Tailoring } from './model';
import type { InterviewPrepLatest } from './interviewPrep';

/** Every query of the feature starts with this key, so a change refreshes them all. */
export const tailoringKey = ['tailoring'] as const;
export const pageSize = 20;
/** How often a running tailoring (or cover letter) is asked for again. */
export const pollMs = 2000;

/** The owner's tailorings (of one listing when given), newest first, a page at a time. */
export function useTailorings(listingId?: string, limit = pageSize) {
  return useInfiniteQuery({
    queryKey: [...tailoringKey, 'list', listingId ?? null, limit],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/tailorings', {
          params: {
            query: { limit, ...(pageParam ? { before: pageParam } : {}), ...(listingId ? { listing_id: listingId } : {}) },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    placeholderData: keepPreviousData,
  });
}

function needsPolling(t: Tailoring | undefined): boolean {
  return isWorking(t?.status) || isWorking(t?.cover_letter?.status);
}

/** One tailoring; asked for again every few seconds while it (or its letter) is being made. */
export function useTailoring(id: string) {
  return useQuery({
    queryKey: [...tailoringKey, 'detail', id],
    queryFn: () => call(api.GET('/api/v1/tailorings/{id}', { params: { path: { id } } })),
    refetchInterval: (query) => (needsPolling(query.state.data) ? pollMs : false),
  });
}

/** The keyword match of a listing and the main CV, without AI. */
export function useMatchPreview(listingId: string) {
  return useQuery({
    queryKey: [...tailoringKey, 'match-preview', listingId],
    queryFn: () => call(api.GET('/api/v1/tailorings/match-preview', { params: { query: { listing_id: listingId } } })),
    retry: false,
  });
}

/** The tailored CV's HTML for the sandboxed preview frame, again for every revision. */
export function usePreview(id: string, revision: number) {
  return useQuery({
    queryKey: [...tailoringKey, 'preview', id, revision],
    queryFn: () => call(api.GET('/api/v1/tailorings/{id}/preview', { params: { path: { id } }, parseAs: 'text' })),
    staleTime: Infinity,
    placeholderData: (previous) => previous,
  });
}

export type ExportFormat = 'pdf' | 'docx';
export type ExportKind = 'cv' | 'letter' | 'prep';

export interface DownloadedFile {
  blob: Blob;
  filename: string;
}

function exportRequest(id: string, kind: ExportKind, format: ExportFormat, version?: number) {
  switch (kind) {
    case 'cv':
      return api.GET('/api/v1/tailorings/{id}/export', { params: { path: { id }, query: { format } }, parseAs: 'blob' });
    case 'letter':
      return api.GET('/api/v1/tailorings/{id}/cover-letter/export', { params: { path: { id }, query: { format } }, parseAs: 'blob' });
    case 'prep':
      return api.GET('/api/v1/tailorings/{id}/interview-prep/export', {
        params: { path: { id }, query: { format, ...(version ? { version } : {}) } },
        parseAs: 'blob',
      });
  }
}

/** The tailored CV, its cover letter or an interview preparation as a file, with the name the backend gives it. */
export async function fetchExport(id: string, kind: ExportKind, format: ExportFormat, version?: number): Promise<DownloadedFile> {
  const request = exportRequest(id, kind, format, version);
  const blob = await call(request);
  const { response } = await request;
  return { blob, filename: filenameFrom(response.headers.get('Content-Disposition')) ?? `CV.${format}` };
}

/** Whether an AI provider is configured (GET /api/v1/info); the basic preparation stands in without one. */
export function useAiConfigured() {
  return useQuery({
    queryKey: [...tailoringKey, 'info'],
    queryFn: () => call(api.GET('/api/v1/info')),
    select: (info) => info.ai_configured,
    staleTime: 60_000,
  });
}

/** The key of a tailoring's interview preparations (every version). */
export function prepKey(id: string) {
  return [...tailoringKey, 'interview-prep', id] as const;
}

function prepWorking(data: InterviewPrepLatest | undefined): boolean {
  return isWorking(data?.prep?.status);
}

/** The newest interview preparation of a tailoring (or one version); asked for again while it is written. */
export function useInterviewPrep(id: string, version: number | null) {
  return useQuery({
    queryKey: [...prepKey(id), 'latest', version],
    queryFn: () =>
      call(api.GET('/api/v1/tailorings/{id}/interview-prep', { params: { path: { id }, query: version ? { version } : {} } })),
    refetchInterval: (query) => (prepWorking(query.state.data) ? pollMs : false),
    placeholderData: keepPreviousData,
  });
}

/** The versions of a tailoring's interview preparation, newest first, a page at a time. */
export function useInterviewPrepVersions(id: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...prepKey(id), 'versions'],
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/tailorings/{id}/interview-prep/versions', {
          params: { path: { id }, query: { limit: pageSize, ...(pageParam ? { before: pageParam } : {}) } },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
    enabled,
  });
}

/** The basic interview preparation without AI. */
export function useBasicInterviewPrep(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...prepKey(id), 'basic'],
    queryFn: () => call(api.GET('/api/v1/tailorings/{id}/interview-prep/basic', { params: { path: { id } } })),
    enabled,
  });
}