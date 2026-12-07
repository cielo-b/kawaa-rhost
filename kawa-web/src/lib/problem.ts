/**
 * Errors from the Kawaa API, which answers with RFC 9457 problem details and a
 * stable `code` (see the backend's httpx package).
 */

export interface FieldError {
  field: string;
  message: string;
}

export interface Problem {
  type?: string;
  title?: string;
  status?: number;
  code?: string;
  detail?: string;
  details?: unknown;
  errors?: FieldError[];
  request_id?: string;
}

/** The server answered with an error. `code` is stable and safe to branch on. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly fields: FieldError[] = [],
    readonly details?: unknown,
    readonly requestId?: string,
  ) {
    super(message);
    this.name = 'ApiError';
  }

  /** The message for one field, if the server blamed it. */
  fieldMessage(field: string): string | null {
    return this.fields.find((f) => f.field === field)?.message ?? null;
  }
}

/** The server could not be reached at all (offline, DNS, CORS, proxy down). */
export class NetworkError extends Error {
  constructor(message = 'Cannot reach the server.') {
    super(message);
    this.name = 'NetworkError';
  }
}

/** What `toApiError` needs from a failed request. */
export interface FailedResponse {
  status: number;
  statusText?: string;
  /** The parsed body, which is problem details when the API produced it. */
  body?: unknown;
}

/**
 * Turns a failed request into an ApiError or a NetworkError. Status 0 keeps the
 * meaning it had under HttpClient: no HTTP answer came back at all.
 */
export function toApiError(res: FailedResponse): ApiError | NetworkError {
  if (res.status === 0) {
    return new NetworkError('Cannot reach the server. Is the API running on port 8080?');
  }
  // A proxy or a crash can answer with HTML or plain text rather than JSON.
  const p: Problem = isProblem(res.body) ? res.body : {};
  const message =
    p.detail || p.title || res.statusText || `The server answered with HTTP ${res.status}.`;
  return new ApiError(
    res.status,
    p.code ?? `http_${res.status}`,
    message,
    p.errors ?? [],
    p.details,
    p.request_id,
  );
}

function isProblem(body: unknown): body is Problem {
  return typeof body === 'object' && body !== null && !Array.isArray(body);
}

/** A message to show the user for anything thrown by the API layer. */
export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  if (e instanceof NetworkError) return e.message;
  return e instanceof Error ? e.message : String(e);
}
