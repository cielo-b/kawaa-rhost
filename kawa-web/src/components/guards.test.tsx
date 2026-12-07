import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { RequireSignedIn } from './guards';

import { SessionProvider } from '@/lib/session';
import { tokenStore } from '@/lib/tokens';

const replace = vi.fn();
const router = { replace };
vi.mock('next/navigation', () => ({ useRouter: () => router }));

const tokens = {
  token_type: 'Bearer',
  access_token: 'access',
  access_token_expires_at: '2999-01-01T00:00:00Z',
  refresh_token: 'refresh',
  refresh_token_expires_at: '2999-01-01T00:00:00Z',
  active_organization_id: null,
};

const me = { user: { full_name: 'A', is_platform_admin: false }, organizations: [] };

let status = 503;
const fetch = vi.fn(
  async () =>
    new Response(JSON.stringify(status === 200 ? { ...me, permissions: [] } : {}), {
      status,
      headers: { 'content-type': 'application/json' },
    }),
);

const tick = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));

async function open() {
  render(
    <SessionProvider>
      <RequireSignedIn>
        <p>The page</p>
      </RequireSignedIn>
    </SessionProvider>,
  );
  await tick();
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('fetch', fetch);
  tokenStore.set(tokens);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  tokenStore.set(null);
});

describe('opening a page while the server is busy', () => {
  it('waits there instead of going to sign in, and opens once the server answers', async () => {
    status = 503;
    await open();
    expect(screen.getByRole('heading').textContent).toBe('Cannot reach the server');
    expect(replace).not.toHaveBeenCalled();

    await tick(2000);
    expect(fetch.mock.calls.length).toBeGreaterThan(1);
    expect(screen.queryByText('The page')).toBeNull();

    status = 200;
    await tick(30_000);
    expect(screen.getByText('The page')).toBeTruthy();
    expect(replace).not.toHaveBeenCalled();
  });

  it('can be tried at once', async () => {
    status = 503;
    await open();
    status = 200;
    fireEvent.click(screen.getByRole('button', { name: 'Try now' }));
    await tick();
    expect(screen.getByText('The page')).toBeTruthy();
  });

  it('still goes to sign in when the session is refused', async () => {
    status = 401;
    await open();
    expect(replace).toHaveBeenCalledWith(expect.stringMatching(/^\/login/));
    expect(tokenStore.snapshot()).toBeNull();
  });
});
