/**
 * Short messages that appear over the page after something happens, and go away by themselves.
 *
 * A plain module rather than a context, for the same reason as tokens.ts: the fetch client raises
 * them from outside rendering. The `<Toaster>` reads the list with `useSyncExternalStore`, so
 * `snapshot` returns the same array until it changes.
 */
export type ToastKind = 'success' | 'error';

export interface Toast {
  id: number;
  kind: ToastKind;
  message: string;
}

/** How long each stays, in milliseconds. A failure stays longer: it has more to read and act on. */
export const TOAST_MS: Record<ToastKind, number> = { success: 4000, error: 8000 };

/** Most that show at once; the oldest goes first, so a burst cannot cover the page. */
const MAX_SHOWN = 4;

/** One shared empty list: React needs the server snapshot to be the same object every time. */
const NONE: Toast[] = [];

let toasts: Toast[] = NONE;
let nextId = 1;
const listeners = new Set<() => void>();

function emit(): void {
  for (const listener of listeners) listener();
}

function add(kind: ToastKind, message: string): number {
  const text = message.trim();
  if (!text) return -1;
  // The same message twice in a row is one toast, not a stack of them.
  const last = toasts.at(-1);
  if (last && last.kind === kind && last.message === text) return last.id;
  const id = nextId++;
  toasts = [...toasts, { id, kind, message: text }].slice(-MAX_SHOWN);
  emit();
  return id;
}

export const toast = {
  success: (message: string) => add('success', message),
  error: (message: string) => add('error', message),

  dismiss(id: number): void {
    const next = toasts.filter((t) => t.id !== id);
    if (next.length === toasts.length) return;
    toasts = next;
    emit();
  },

  snapshot: (): Toast[] => toasts,
  serverSnapshot: (): Toast[] => NONE,

  subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },

  /** For tests. */
  clear(): void {
    toasts = [];
    emit();
  },
};
