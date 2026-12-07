'use client';

import { useSyncExternalStore } from 'react';

/**
 * One query-string parameter, read safely in a statically exported app.
 *
 * `useSearchParams` is avoided here: under `output: 'export'` it forces the
 * page into a Suspense boundary. Reading `window.location` during render would
 * not match the prerendered HTML, which has no query string, and reading it in
 * an effect means setting state from an effect. `useSyncExternalStore` is the
 * tool for exactly this: a server snapshot for the prerender, the real value
 * once hydrated.
 *
 * Every page that uses this sits behind a guard that renders a spinner until
 * the session is known, which is after hydration — so by the time a screen
 * reads this, it is the real query string rather than the prerender's blank.
 */
export function useQueryParam(name: string): string | null {
  const search = useSyncExternalStore(subscribe, browserSearch, serverSearch);
  return new URLSearchParams(search).get(name);
}

/**
 * The readers of the address bar.
 *
 * They are kept here rather than relying on `popstate` alone because
 * `setQueryParam` below changes the URL without a navigation, which fires no
 * event. Holding the subscribers lets that setter tell them directly, so the
 * address bar stays the one source of truth for a screen's selection instead
 * of being mirrored into state that could drift from it.
 */
const listeners = new Set<() => void>();

function notify(): void {
  for (const listener of listeners) listener();
}

function subscribe(onChange: () => void): () => void {
  // Back and forward change the query string without remounting.
  if (listeners.size === 0) window.addEventListener('popstate', notify);
  listeners.add(onChange);
  return () => {
    listeners.delete(onChange);
    if (listeners.size === 0) window.removeEventListener('popstate', notify);
  };
}

/**
 * Puts one parameter in the address bar, so what a screen is showing can be
 * bookmarked, shared and reloaded.
 *
 * It replaces rather than pushes: picking a season from a dropdown is not a
 * place in history, and pushing would make Back step through every choice the
 * user tried instead of leaving the page.
 */
export function setQueryParam(name: string, value: string | null): void {
  const url = new URL(window.location.href);
  if (value === null || value === '') url.searchParams.delete(name);
  else url.searchParams.set(name, value);
  window.history.replaceState(window.history.state, '', url);
  notify();
}

/** A string, so React's identity check is a value comparison. */
function browserSearch(): string {
  return window.location.search;
}

function serverSearch(): string {
  return '';
}
