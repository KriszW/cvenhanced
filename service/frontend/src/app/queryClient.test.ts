import { describe, expect, it } from 'vitest';
import { ApiError } from '@/shared/api/errors';
import { shouldRetry } from './queryClient';

describe('shouldRetry', () => {
  it('retries a missing answer and a server error, at most twice', () => {
    expect(shouldRetry(0, ApiError.network(null))).toBe(true);
    expect(shouldRetry(1, new ApiError({ kind: 'http', httpStatus: 502 }))).toBe(true);
    expect(shouldRetry(2, ApiError.network(null))).toBe(false);
  });

  it('never retries a 4xx or an error that is not from the API', () => {
    expect(shouldRetry(0, new ApiError({ kind: 'api', httpStatus: 404, statusName: 'TOKEN_NOT_FOUND' }))).toBe(false);
    expect(shouldRetry(0, new ApiError({ kind: 'api', httpStatus: 401, statusName: 'LOGIN_REQUIRED' }))).toBe(false);
    expect(shouldRetry(0, new Error('render'))).toBe(false);
  });
});
