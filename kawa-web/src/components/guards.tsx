'use client';

import { useRouter } from 'next/navigation';
import { useEffect, type ReactNode } from 'react';

import { useSession } from '@/lib/session';
import { Button } from './ui/button';
import { Banner, Loading } from './ui/layout';

/**
 * Route guards, as wrappers rather than Angular's `canActivate` functions.
 *
 * Each waits for `session.ready` — the first /me has settled — before deciding,
 * so a page opened straight from a bookmark does not flash the sign-in screen
 * on the way in. They are a convenience and a courtesy, not a security
 * boundary: the API checks every request, and these only keep the user out of
 * pages that would fail for them anyway.
 */

/** Where the user is now, to come back to after signing in. */
function here(): string {
  if (typeof window === 'undefined') return '/';
  return `${window.location.pathname}${window.location.search}`;
}

/**
 * Shown in place of a page while a signed-in user's profile cannot be loaded. They stay where they
 * are: the session may well be good, and signing in again would not help.
 */
function Unreachable() {
  const session = useSession();
  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 p-6">
      <h1 className="text-xl font-extrabold text-ink">Cannot reach the server</h1>
      <Banner kind="warn">
        It is busy or your connection dropped. You are still signed in, and this page will open by
        itself once the server answers.
      </Banner>
      <div className="flex flex-wrap gap-2">
        <Button busy={session.loading} onPress={() => void session.refreshMe().catch(() => {})}>
          Try now
        </Button>
        <Button variant="ghost" onPress={() => void session.signOut()}>
          Sign out
        </Button>
      </div>
    </main>
  );
}

/** Requires a signed-in user; anyone else is sent to sign in. */
export function RequireSignedIn({ children }: { children: ReactNode }) {
  const session = useSession();
  const router = useRouter();
  const allowed = session.me !== null;

  useEffect(() => {
    if (!session.ready || allowed || session.unreachable) return;
    const returnTo = here();
    const query = returnTo.startsWith('/login') ? '' : `?returnTo=${encodeURIComponent(returnTo)}`;
    router.replace(`/login${query}`);
  }, [session.ready, allowed, session.unreachable, router]);

  if (session.ready && session.unreachable) return <Unreachable />;
  if (!session.ready || !allowed) return <Loading label="Checking your session…" />;
  return <>{children}</>;
}

/** Keeps a signed-in user away from the sign-in page. */
export function RequireSignedOut({ children }: { children: ReactNode }) {
  const session = useSession();
  const router = useRouter();
  const signedIn = session.me !== null;

  useEffect(() => {
    if (!session.ready || !signedIn) return;
    router.replace('/');
  }, [session.ready, signedIn, router]);

  if (session.ready && session.unreachable) return <Unreachable />;
  if (!session.ready || signedIn) return <Loading label="Checking your session…" />;
  return <>{children}</>;
}

export interface GuardProps {
  children: ReactNode;
  /** The user needs at least one of these permissions. */
  permissions?: string[];
  /** One of the permissions must be held for the whole organization; a site's role is not enough. */
  orgWide?: boolean;
  /**
   * Requires either administrator tier, acting outside an organization. These
   * are flags on the user rather than roles, so they are not permissions: a
   * member of nothing holds none. Mirrors the API's RequireAdminTier.
   */
  adminTier?: boolean;
  /**
   * Requires the system tier, which alone appoints administrators. Mirrors the
   * API's RequireSystemAdmin.
   */
  systemAdmin?: boolean;
}

/**
 * Requires a permission or an administrator tier. A signed-in user who is not
 * allowed here goes to their home page rather than the sign-in page.
 */
export function Guard({
  children,
  permissions,
  orgWide = false,
  adminTier = false,
  systemAdmin = false,
}: GuardProps) {
  const session = useSession();
  const router = useRouter();

  const allowed = session.me
    ? systemAdmin
      ? session.inAdminMode && session.adminLevel === 'system'
      : adminTier
        ? session.inAdminMode
        : !permissions ||
          (orgWide ? permissions.some(session.canOrgWide) : session.canAny(...permissions))
    : false;

  useEffect(() => {
    if (!session.ready || !session.me || allowed) return;
    router.replace('/');
  }, [session.ready, session.me, allowed, router]);

  if (!session.ready || !session.me) return <Loading label="Checking your session…" />;
  if (!allowed) return <Loading label="Taking you back…" />;
  return <>{children}</>;
}
