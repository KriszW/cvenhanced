import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';
import type { CvAccent, CvTemplateId } from './model';

export const cvQueryKey = ['candidate', 'cv'] as const;
export const cvRevisionsQueryKey = ['candidate', 'cv', 'revisions'] as const;
export const revisionsPageSize = 20;

/** GET /api/v1/cv: the main CV, or the sample while none is saved. */
export function useMainCv() {
  return useQuery({
    queryKey: cvQueryKey,
    queryFn: () => call(api.GET('/api/v1/cv')),
    // The editor owns the document once loaded; a refetch only happens on purpose (reload, restore).
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
}

export interface PreviewOptions {
  template?: CvTemplateId;
  accent?: CvAccent;
}

/** GET /api/v1/cv/preview: the saved CV's HTML, again after every save (the revision is in the key). */
export function useCvPreview(revision: number, options: PreviewOptions = {}) {
  return useQuery({
    queryKey: [...cvQueryKey, 'preview', revision, options.template ?? null, options.accent ?? null],
    queryFn: () => call(api.GET('/api/v1/cv/preview', { params: { query: options }, parseAs: 'text' })),
    staleTime: Infinity,
    placeholderData: (previous) => previous,
  });
}

/** GET /api/v1/cv/templates. */
export function useCvTemplates() {
  return useQuery({
    queryKey: ['candidate', 'cv-templates'],
    queryFn: () => call(api.GET('/api/v1/cv/templates')),
    staleTime: Infinity,
  });
}

/** GET /api/v1/cv/photo as an object URL (img-src allows blob:); null without a photo. */
export function useCvPhotoUrl(photoId: string | undefined) {
  return useQuery({
    queryKey: [...cvQueryKey, 'photo', photoId ?? null],
    enabled: photoId !== undefined,
    queryFn: async () => URL.createObjectURL(await call(api.GET('/api/v1/cv/photo', { parseAs: 'blob' }))),
    staleTime: Infinity,
    gcTime: 0,
  });
}

/** GET /api/v1/cv/revisions, a page at a time, most recently replaced first. */
export function useCvRevisions(enabled: boolean) {
  return useInfiniteQuery({
    queryKey: cvRevisionsQueryKey,
    enabled,
    queryFn: ({ pageParam }) =>
      call(
        api.GET('/api/v1/cv/revisions', {
          params: { query: pageParam ? { limit: revisionsPageSize, before: pageParam } : { limit: revisionsPageSize } },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
  });
}

export type ExportFormat = 'pdf' | 'docx';

export interface CvFile {
  blob: Blob;
  filename: string;
}

/** GET /api/v1/cv/export: the saved CV as a file, with the name the backend gives it. */
export async function fetchCvFile(format: ExportFormat): Promise<CvFile> {
  const request = api.GET('/api/v1/cv/export', { params: { query: { format } }, parseAs: 'blob' });
  const blob = await call(request);
  const { response } = await request;
  return { blob, filename: filenameFrom(response.headers.get('Content-Disposition')) ?? `CV.${format}` };
}

/** The file name of a Content-Disposition header: filename* (UTF-8) first, then filename. */
export function filenameFrom(header: string | null): string | null {
  if (!header) return null;
  const star = /filename\*=UTF-8''([^;]+)/i.exec(header);
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1]);
    } catch {
      // fall back to the plain name
    }
  }
  const plain = /filename="([^"]+)"/i.exec(header);
  return plain?.[1] ?? null;
}
