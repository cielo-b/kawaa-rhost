'use client';

import { useEffect, useSyncExternalStore } from 'react';

import { TOAST_MS, toast, type Toast } from '@/lib/toast';

const LOOK = {
  success: 'border-ok/40 bg-ok-soft text-ok',
  error: 'border-danger/40 bg-danger-soft text-danger',
} as const;

/**
 * Where toasts appear: the bottom of the screen, over the page. A success is announced politely and
 * a failure at once, so a screen reader hears both without the page moving. Mounted once, in the
 * root layout.
 */
export function Toaster() {
  const toasts = useSyncExternalStore(toast.subscribe, toast.snapshot, toast.serverSnapshot);
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-4 z-[60] flex flex-col items-center gap-2 px-4">
      {toasts.map((t) => (
        <ToastItem key={t.id} toast={t} />
      ))}
    </div>
  );
}

function ToastItem({ toast: t }: { toast: Toast }) {
  useEffect(() => {
    const timer = setTimeout(() => toast.dismiss(t.id), TOAST_MS[t.kind]);
    return () => clearTimeout(timer);
  }, [t.id, t.kind]);

  return (
    <div
      role={t.kind === 'error' ? 'alert' : 'status'}
      className={`pointer-events-auto flex w-full max-w-md items-start gap-3 rounded-card border px-4 py-3 text-sm font-semibold shadow-lg ${LOOK[t.kind]}`}
    >
      <span className="flex-1 whitespace-pre-line">{t.message}</span>
      <button
        type="button"
        aria-label="Dismiss message"
        onClick={() => toast.dismiss(t.id)}
        className="-my-1 rounded-field px-2 py-1 text-lg leading-none hover:bg-white/60"
      >
        <span aria-hidden="true">×</span>
      </button>
    </div>
  );
}
