'use client';

import { useEffect, useState } from 'react';

import type { Page } from './models';
import { useResource } from './resource';

/** The value, but only once it has stopped changing for `ms`: a search box asks the server after a pause, not per key. */
export function useDebounced<T>(value: T, ms = 300): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return settled;
}

export interface ServerPage<T> {
  items: T[];
  isLoading: boolean;
  error: unknown;
  /** 1-based; the API pages by cursor, so there is no total to count to. */
  page: number;
  hasPrevious: boolean;
  hasNext: boolean;
  size: number;
  next: () => void;
  previous: () => void;
  setSize: (size: number) => void;
  reload: () => void;
}

/**
 * One page at a time from a cursor-paged list, with the filters applied by the server.
 *
 * `resetKey` stands for everything the request depends on besides the cursor (the filters). When
 * it or the page size changes the list starts again at page 1; that is derived from the key, not
 * set in an effect. Going back pops a cursor already seen, so Previous costs no guess.
 */
export function useServerPage<T>(
  load: (cursor: string | null, limit: number) => Promise<Page<T>>,
  resetKey: string,
  initialSize = 25,
): ServerPage<T> {
  const [size, setSizeState] = useState(initialSize);
  const scope = `${resetKey}|${size}`;
  const [trail, setTrail] = useState<{ scope: string; cursors: (string | null)[] }>({
    scope,
    cursors: [null],
  });
  const cursors = trail.scope === scope ? trail.cursors : [null];
  const cursor = cursors[cursors.length - 1] ?? null;

  const res = useResource<Page<T> | null>(() => load(cursor, size), null, [scope, cursor]);
  const nextCursor = res.value?.next_cursor ?? null;

  return {
    items: res.value?.items ?? [],
    isLoading: res.isLoading,
    error: res.error,
    page: cursors.length,
    hasPrevious: cursors.length > 1,
    hasNext: nextCursor !== null,
    size,
    next: () => {
      if (nextCursor) setTrail({ scope, cursors: [...cursors, nextCursor] });
    },
    previous: () => setTrail({ scope, cursors: cursors.slice(0, -1) }),
    setSize: (n) => setSizeState(n),
    reload: res.reload,
  };
}
