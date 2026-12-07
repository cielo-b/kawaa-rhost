import type { Tokens } from './models';

const STORAGE_KEY = 'kawaa.tokens';
const DEVICE_KEY = 'kawaa.device_id';

/**
 * Where the session lives between page loads.
 *
 * Tokens are kept in localStorage so a reload does not sign the user out. That
 * trades XSS exposure for usability, which is the usual call for an internal
 * dashboard: access tokens are short-lived (15 minutes by default) and refresh
 * tokens rotate on every use, so a stolen pair is quickly useless. Moving to
 * an httpOnly cookie would need a backend change.
 *
 * This is a plain module rather than a React context because the fetch client
 * in api.ts needs it outside of rendering. Components read it through
 * `useSyncExternalStore`, which is why `snapshot` returns a cached object: a
 * fresh one on every call would spin the render loop.
 */

/** `undefined` means localStorage has not been read yet. */
let current: Tokens | null | undefined;
const listeners = new Set<() => void>();

export const tokenStore = {
  /** The current session. Always null while server-rendering. */
  snapshot(): Tokens | null {
    if (typeof window === 'undefined') return null;
    if (current === undefined) current = read();
    return current;
  },

  /** Null during prerender, so hydration starts from the same value. */
  serverSnapshot(): Tokens | null {
    return null;
  },

  set(tokens: Tokens | null): void {
    current = tokens;
    try {
      if (tokens) localStorage.setItem(STORAGE_KEY, JSON.stringify(tokens));
      else localStorage.removeItem(STORAGE_KEY);
    } catch {
      // Private mode or blocked storage: the session still works until reload.
    }
    for (const listener of listeners) listener();
  },

  subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },

  accessToken(): string | null {
    return tokenStore.snapshot()?.access_token ?? null;
  },

  refreshToken(): string | null {
    return tokenStore.snapshot()?.refresh_token ?? null;
  },
};

function read(): Tokens | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const t = JSON.parse(raw) as Tokens;
    // A refresh token that has already expired cannot start a session.
    if (!t.refresh_token || Date.parse(t.refresh_token_expires_at) < Date.now()) return null;
    return t;
  } catch {
    return null;
  }
}

/**
 * A stable id for this browser. The API binds refresh tokens to a device, so
 * reusing one id keeps a reload from looking like a new sign-in.
 */
export function deviceId(): string {
  try {
    const saved = localStorage.getItem(DEVICE_KEY);
    if (saved) return saved;
    const id = crypto.randomUUID();
    localStorage.setItem(DEVICE_KEY, id);
    return id;
  } catch {
    return crypto.randomUUID();
  }
}

/** Keeps only the token fields, dropping anything else a response carried. */
export function tokensOf(t: Tokens): Tokens {
  return {
    token_type: t.token_type,
    access_token: t.access_token,
    access_token_expires_at: t.access_token_expires_at,
    refresh_token: t.refresh_token,
    refresh_token_expires_at: t.refresh_token_expires_at,
    active_organization_id: t.active_organization_id,
  };
}
