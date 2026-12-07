'use client';

import Link from 'next/link';

import { AppDownloadCard } from '@/components/app-download';

/**
 * The same download without signing in, for a phone that has no account yet: a link to it from the sign-in
 * page, or the address itself, sent to somebody.
 */
export default function InstallPage() {
  return (
    <main className="min-h-dvh bg-brand-soft/40 px-4 py-10">
      <div className="mx-auto w-full max-w-3xl">
        <div className="mb-6 text-center">
          <p className="text-3xl font-extrabold tracking-tight text-brand-dark">Kawaa</p>
          <p className="mt-1 text-sm text-muted">Get the Android app</p>
        </div>
        <AppDownloadCard />
        <p className="mt-6 text-center text-sm">
          <Link href="/login" className="font-semibold text-brand-dark underline">
            Back to sign in
          </Link>
        </p>
      </div>
    </main>
  );
}
