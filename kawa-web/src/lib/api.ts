import type { Page, Tokens } from './models';
import { ApiError, toApiError } from './problem';
import { toast } from './toast';
import { tokenStore, tokensOf } from './tokens';

/**
 * Where the API lives. Empty means same-origin, which is how both dev and
 * production work: `next dev` rewrites /api to localhost:8080 (next.config.ts)
 * and Nginx serves the built app next to the API. Set
 * NEXT_PUBLIC_API_BASE_URL to point a local dashboard at a remote API.
 */
const API_BASE_URL = (process.env.NEXT_PUBLIC_API_BASE_URL ?? '').replace(/\/+$/, '');

/** Query values; undefined, null and '' are left out of the request. */
export type Query = Record<string, string | number | boolean | null | undefined>;

/**
 * The only endpoints that take no access token. They are also the ones a 401
 * must not trigger a refresh for: a refused login is an answer, not an expiry,
 * and a refused refresh means the session is over. The second sign-in step takes
 * a challenge token in the body instead of an access token, and is answered 401
 * when that challenge has expired.
 */
const UNAUTHENTICATED = [
  '/auth/login',
  '/auth/refresh',
  '/auth/2fa/verify',
  '/auth/2fa/enroll/setup',
  '/auth/2fa/enroll/enable',
  '/app/android/info',
];

/**
 * Whether a request's outcome is announced in a toast: anything that changes data, except signing
 * in and out and the two-step steps, which show their result in their own screen.
 */
function announces(method: string, path: string): boolean {
  return method !== 'GET' && !path.startsWith('/auth/');
}

/** What a finished change says, when the page has no wording of its own. */
const DONE: Record<string, string> = {
  POST: 'Done',
  PUT: 'Saved',
  PATCH: 'Saved',
  DELETE: 'Removed',
};

function url(path: string, query?: Query): string {
  const base = `${API_BASE_URL}/api/v1${path}`;
  if (!query) return base;
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== null && value !== '') params.set(key, String(value));
  }
  const qs = params.toString();
  return qs ? `${base}?${qs}` : base;
}

/**
 * Renews the access token.
 *
 * Refresh tokens are single-use and rotate, so two requests failing at once
 * must share one renewal — sending the same refresh token twice looks like
 * token theft to the API and ends the whole session. The in-flight promise is
 * module-level for exactly that reason.
 */
let refreshInFlight: Promise<Tokens | null> | null = null;

function refresh(): Promise<Tokens | null> {
  refreshInFlight ??= runRefresh().finally(() => {
    refreshInFlight = null;
  });
  return refreshInFlight;
}

async function runRefresh(): Promise<Tokens | null> {
  const refreshToken = tokenStore.refreshToken();
  if (!refreshToken) return null;
  try {
    const tokens = await send<Tokens>('POST', '/auth/refresh', {
      body: { refresh_token: refreshToken },
    });
    tokenStore.set(tokensOf(tokens));
    return tokens;
  } catch (e) {
    // A busy server or a dropped connection says nothing about the session, so
    // the tokens are kept for the next try and the caller gets that failure.
    if (!(e instanceof ApiError && (e.status === 401 || e.status === 403))) throw e;
    // Refused: the session is over. Clearing the tokens is what tells the guards
    // to send the user to the sign-in page, so no navigation happens here.
    tokenStore.set(null);
    return null;
  }
}

interface Options {
  body?: unknown;
  /** A multipart form, for a file. The browser sets its Content-Type, with the boundary. */
  form?: FormData;
  /** Answer with the response as a file rather than parsed JSON. */
  file?: boolean;
  query?: Query;
  /** Set once a 401 has already been retried, so one renewal is the limit. */
  retried?: boolean;
}

/**
 * One request: adds the access token, renews it once when the server says it
 * has expired, and turns problem details into ApiError (see problem.ts).
 */
async function request<T>(method: string, path: string, options: Options = {}): Promise<T> {
  const open = UNAUTHENTICATED.some((p) => path.endsWith(p));
  const token = open ? null : tokenStore.accessToken();

  const headers: Record<string, string> = { Accept: 'application/json' };
  if (options.body !== undefined) headers['Content-Type'] = 'application/json';
  if (options.file) delete headers['Accept'];
  if (token) headers['Authorization'] = `Bearer ${token}`;

  let response: Response;
  try {
    response = await fetch(url(path, options.query), {
      method,
      headers,
      body: options.form ?? (options.body === undefined ? undefined : JSON.stringify(options.body)),
    });
  } catch {
    // fetch only rejects when no HTTP answer came back at all.
    throw toApiError({ status: 0 });
  }

  if (response.status === 401 && !open && !options.retried) {
    const tokens = await refresh();
    if (tokens) return request<T>(method, path, { ...options, retried: true });
  }

  if (options.file && response.ok) return (await response.blob()) as T;

  const body = await parse(response);
  if (!response.ok) {
    throw toApiError({ status: response.status, statusText: response.statusText, body });
  }
  return body as T;
}

/**
 * One request, announced: a toast on success and on failure for anything that changes data. A 401 is
 * not announced, because the session ending is shown by the sign-in page, and a field error says so
 * briefly, since the form shows which field.
 */
async function send<T>(method: string, path: string, options: Options = {}): Promise<T> {
  try {
    const result = await request<T>(method, path, options);
    if (announces(method, path)) toast.success(DONE[method] ?? 'Done');
    return result;
  } catch (e) {
    if (announces(method, path) && !(e instanceof ApiError && e.status === 401)) {
      toast.error(
        e instanceof ApiError && e.fields.length > 0
          ? 'Some details need fixing. Check the form.'
          : e instanceof Error
            ? e.message
            : 'Something went wrong.',
      );
    }
    throw e;
  }
}

/** The parsed body, or undefined for 204 and anything that is not JSON. */
async function parse(response: Response): Promise<unknown> {
  if (response.status === 204) return undefined;
  const text = await response.text();
  if (!text) return undefined;
  const type = response.headers.get('content-type') ?? '';
  if (!type.includes('json')) return text;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return text;
  }
}

/**
 * The Kawaa API, as promises: they suit both form submissions and the
 * `useResource` loaders. Authentication is handled above, not by callers.
 */
export const api = {
  get<T>(path: string, query?: Query): Promise<T> {
    return send<T>('GET', path, { query });
  },

  post<T>(path: string, body?: unknown): Promise<T> {
    return send<T>('POST', path, { body: body ?? {} });
  },

  patch<T>(path: string, body: unknown): Promise<T> {
    return send<T>('PATCH', path, { body });
  },

  /** Replaces a whole collection, as PUT /members/{id}/roles does. */
  put<T>(path: string, body: unknown): Promise<T> {
    return send<T>('PUT', path, { body });
  },

  /** Sends a file as a multipart form; `fields` are the other form values. */
  upload<T>(path: string, fields: Record<string, string>, file: File): Promise<T> {
    const form = new FormData();
    for (const [key, value] of Object.entries(fields)) form.set(key, value);
    form.set('file', file);
    return send<T>('POST', path, { form });
  },

  /**
   * Sends one large file as the whole request body, saying how far it has got. It goes by
   * XMLHttpRequest because fetch cannot report the progress of what it sends.
   */
  async sendFile<T>(path: string, file: Blob, type: string, onProgress: (part: number) => void) {
    // Asked first, so that a session about to run out is renewed now and not after the whole file.
    await send<unknown>('GET', '/me');
    return new Promise<T>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open('POST', url(path));
      xhr.setRequestHeader('Accept', 'application/json');
      xhr.setRequestHeader('Content-Type', type);
      const token = tokenStore.accessToken();
      if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`);
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable) onProgress(e.loaded / e.total);
      };
      xhr.onerror = () => reject(toApiError({ status: 0 }));
      xhr.onload = () => {
        let body: unknown = xhr.responseText;
        try {
          body = JSON.parse(xhr.responseText);
        } catch {
          // A proxy's own page: the status says what happened.
        }
        if (xhr.status >= 200 && xhr.status < 300) resolve(body as T);
        else reject(toApiError({ status: xhr.status, statusText: xhr.statusText, body }));
      };
      xhr.send(file);
    });
  },

  /** A file the API serves, which needs the access token and so cannot be a plain link. */
  file(path: string): Promise<Blob> {
    return send<Blob>('GET', path, { file: true });
  },

  /** Answers 204, so there is nothing to return. */
  async delete(path: string): Promise<void> {
    await send<unknown>('DELETE', path);
  },

  /**
   * A list endpoint that answers with {items: [...]} and no cursor: roles,
   * permissions and organizations.
   */
  async items<T>(path: string, query?: Query): Promise<T[]> {
    return (await send<{ items: T[] }>('GET', path, { query })).items ?? [];
  },

  /**
   * Every item of a cursor-paged list. The dashboard's lists (sites, members,
   * agents, transporters) are small enough to show whole; `cap` stops a runaway
   * loop if a cursor ever repeats.
   */
  async all<T>(path: string, query?: Query, cap = 50): Promise<T[]> {
    const items: T[] = [];
    let cursor: string | null = null;
    for (let page = 0; page < cap; page++) {
      const res: Page<T> = await send<Page<T>>('GET', path, {
        query: { ...query, limit: 200, cursor },
      });
      items.push(...res.items);
      if (!res.next_cursor || res.next_cursor === cursor) break;
      cursor = res.next_cursor;
    }
    return items;
  },
};
