import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api } from './api';
import { NetworkError } from './problem';
import { toast } from './toast';
import { tokenStore } from './tokens';

const old = {
  token_type: 'Bearer',
  access_token: 'old-access',
  access_token_expires_at: '2000-01-01T00:00:00Z',
  refresh_token: 'old-refresh',
  refresh_token_expires_at: '2999-01-01T00:00:00Z',
  active_organization_id: null,
};

function answer(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  });
}

const expired = () => answer(401, { code: 'token_expired' });

/** An API whose access token has expired, with `renewal` answering the refresh. */
function serve(renewal: () => Response) {
  const fetch = vi.fn(async (input: string, init?: RequestInit) => {
    if (input.endsWith('/auth/refresh')) return renewal();
    const headers = init?.headers as Record<string, string>;
    return headers['Authorization'] === 'Bearer new-access' ? answer(200, { ok: true }) : expired();
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

beforeEach(() => tokenStore.set(old));

afterEach(() => {
  vi.unstubAllGlobals();
  tokenStore.set(null);
  toast.clear();
});

describe('renewing the session', () => {
  it('repeats the request with the new token', async () => {
    serve(() => answer(200, { ...old, access_token: 'new-access' }));
    await expect(api.get('/me')).resolves.toEqual({ ok: true });
    expect(tokenStore.accessToken()).toBe('new-access');
  });

  it.each([401, 403])('ends the session when the renewal is refused with %i', async (status) => {
    serve(() => answer(status, { code: 'refused' }));
    await expect(api.get('/me')).rejects.toMatchObject({ status: 401 });
    expect(tokenStore.snapshot()).toBeNull();
  });

  it.each([429, 500, 502, 503])('keeps the session when the renewal gets %i', async (status) => {
    serve(() => answer(status, { code: 'server_busy' }));
    await expect(api.get('/me')).rejects.toMatchObject({ status });
    expect(tokenStore.refreshToken()).toBe('old-refresh');
  });

  it('keeps the session when the renewal gets no answer', async () => {
    serve(() => {
      throw new TypeError('Failed to fetch');
    });
    await expect(api.get('/me')).rejects.toBeInstanceOf(NetworkError);
    expect(tokenStore.refreshToken()).toBe('old-refresh');
  });

  it('renews once for requests that expire together, and can try again later', async () => {
    let up = false;
    const fetch = serve(() =>
      up ? answer(200, { ...old, access_token: 'new-access' }) : answer(503, {}),
    );
    const refreshes = () => fetch.mock.calls.filter(([u]) => u.endsWith('/auth/refresh')).length;

    const both = await Promise.allSettled([api.get('/me'), api.get('/me')]);
    expect(both.map((r) => r.status)).toEqual(['rejected', 'rejected']);
    expect(refreshes()).toBe(1);

    up = true;
    await expect(api.get('/me')).resolves.toEqual({ ok: true });
    expect(refreshes()).toBe(2);
  });
});
