import { isStatusName, type StatusName } from './statusNames';

/**
 * - `api`: the backend answered with an error of the catalogue (status code and name, trace id).
 * - `http`: an error answer without that shape (for example a proxy's 502 page).
 * - `network`: no answer at all (offline, connection refused, aborted).
 */
export type ApiErrorKind = 'api' | 'http' | 'network';

/** The one error type every API call throws. */
export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  /** HTTP status of the answer; null when there was none. */
  readonly httpStatus: number | null;
  readonly statusCode: number | null;
  /** The catalogue name, or null when the answer had none or a name this build does not know. */
  readonly statusName: StatusName | null;
  readonly traceId: string | null;
  readonly details: Readonly<Record<string, unknown>> | null;

  constructor(init: {
    kind: ApiErrorKind;
    httpStatus?: number | null;
    statusCode?: number | null;
    statusName?: StatusName | null;
    traceId?: string | null;
    details?: Record<string, unknown> | null;
    message?: string;
    cause?: unknown;
  }) {
    super(init.message ?? `API error (${init.kind}${init.httpStatus ? ` ${init.httpStatus}` : ''})`, {
      cause: init.cause,
    });
    this.name = 'ApiError';
    this.kind = init.kind;
    this.httpStatus = init.httpStatus ?? null;
    this.statusCode = init.statusCode ?? null;
    this.statusName = init.statusName ?? null;
    this.traceId = init.traceId ?? null;
    this.details = init.details ?? null;
  }

  /** Builds the error from an error answer's status and parsed body (any shape). */
  static fromResponse(httpStatus: number, body: unknown): ApiError {
    if (isRecord(body) && typeof body['status_code'] === 'number' && typeof body['status_name'] === 'string') {
      const name = body['status_name'];
      return new ApiError({
        kind: 'api',
        httpStatus,
        statusCode: body['status_code'],
        statusName: isStatusName(name) ? name : null,
        traceId: typeof body['trace_id'] === 'string' ? body['trace_id'] : null,
        details: isRecord(body['details']) ? body['details'] : null,
        message: typeof body['message'] === 'string' ? body['message'] : name,
      });
    }
    return new ApiError({ kind: 'http', httpStatus });
  }

  static network(cause: unknown): ApiError {
    return new ApiError({ kind: 'network', message: 'No answer from the server', cause });
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}
