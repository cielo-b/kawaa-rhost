'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect } from 'react';

/**
 * Angular's catch-all route sent an unknown path back to the home page; this
 * does the same. The link is there for anyone who arrives with JavaScript still
 * loading, so the page is never a dead end.
 */
export default function NotFound() {
  const router = useRouter();

  useEffect(() => {
    router.replace('/');
  }, [router]);

  return (
    <main className="flex min-h-dvh items-center justify-center px-4 text-center">
      <div>
        <h1 className="text-2xl font-extrabold tracking-tight text-ink">Page not found</h1>
        <p className="mt-2 text-sm text-muted">Taking you back to the dashboard…</p>
        <Link
          href="/"
          className="mt-4 inline-block text-sm font-semibold text-brand underline decoration-line hover:decoration-brand"
        >
          Go to the dashboard
        </Link>
      </div>
    </main>
  );
}
