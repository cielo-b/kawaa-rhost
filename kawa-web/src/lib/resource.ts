'use client';

import { useEffect, useRef, useState } from 'react';

export interface Resource<T> {
  /** The last value loaded, or the fallback until the first load finishes. */
  value: T;
  isLoading: boolean;
  error: unknown;
  /** Runs the loader again, for after a change was saved. */
  reload: () => void;
}

interface Loaded<T> {
  /** Which load produced this, so a stale one is recognisable. */
  key: string;
  value: T;
  error: unknown;
}

/**
 * An async read with loading and error state, the counterpart of Angular's
 * `resource()`. `deps` plays the part `params` did: the loader runs again
 * whenever one of them changes, and a result that arrives after that is
 * dropped rather than overwriting the newer one.
 *
 * `isLoading` is derived by comparing the current `deps` against the ones the
 * held value came from, rather than being set from inside the effect, so a
 * change of deps reads as loading on the very same render. That means `deps`
 * must be JSON-serialisable — in this app they are ids and nothing else.
 */
export function useResource<T>(
  loader: () => Promise<T>,
  fallback: T,
  deps: unknown[],
): Resource<T> {
  const [attempt, setAttempt] = useState(0);
  const [loaded, setLoaded] = useState<Loaded<T>>({ key: '', value: fallback, error: null });

  const key = JSON.stringify([attempt, ...deps]);

  // The loader closes over props and so changes on every render; only `key`
  // should start a new load. This effect is declared first so the ref already
  // holds the current loader by the time the one below runs.
  const loaderRef = useRef(loader);
  useEffect(() => {
    loaderRef.current = loader;
  });

  useEffect(() => {
    let current = true;
    loaderRef.current().then(
      (value) => {
        if (current) setLoaded({ key, value, error: null });
      },
      (error: unknown) => {
        // A failed load keeps whatever was on screen rather than blanking it.
        if (current) setLoaded((previous) => ({ key, value: previous.value, error }));
      },
    );
    return () => {
      current = false;
    };
  }, [key]);

  const isLoading = loaded.key !== key;

  return {
    value: loaded.value,
    isLoading,
    // An error from an older load is not this one's news.
    error: isLoading ? null : loaded.error,
    reload: () => setAttempt((n) => n + 1),
  };
}
