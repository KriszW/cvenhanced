import { QueryClient } from '@tanstack/react-query';
import { isApiError } from '@/shared/api/errors';

const maxRetries = 2;

/** Retries only what may pass on its own: no answer, or the server's 5xx. Never a 4xx. */
export function shouldRetry(failureCount: number, error: unknown): boolean {
  if (failureCount >= maxRetries) return false;
  if (!isApiError(error)) return false;
  if (error.kind === 'network') return true;
  return error.httpStatus !== null && error.httpStatus >= 500;
}

export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: shouldRetry, staleTime: 30_000 },
      mutations: { retry: false },
    },
  });
}
