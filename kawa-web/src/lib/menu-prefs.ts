/**
 * Which groups of the side menu this browser keeps open. An external store over localStorage, so it
 * is read without an effect.
 */
import { useSyncExternalStore } from 'react';

export interface MenuPrefs {
  /** The groups the user opened (true) or closed (false). The others follow the default. */
  groups: Record<string, boolean>;
}

const KEY = 'kawaa.menu';
const DEFAULTS: MenuPrefs = { groups: {} };
/** A menu with no more links than this is short enough to start with every group open. */
const SHORT_MENU = 8;

export function parsePrefs(stored: string | null): MenuPrefs {
  if (!stored) return DEFAULTS;
  try {
    const p = JSON.parse(stored) as Partial<MenuPrefs> | null;
    return { groups: p?.groups ?? {} };
  } catch {
    return DEFAULTS;
  }
}

/** What the user chose for a group; until they do, a long menu opens only the group they are in. */
export function groupOpen(
  prefs: MenuPrefs,
  label: string,
  holdsCurrentPage: boolean,
  links: number,
): boolean {
  return prefs.groups[label] ?? (holdsCurrentPage || links <= SHORT_MENU);
}

const listeners = new Set<() => void>();
/** Kept so that the choice still works where storage is refused, for as long as the page is open. */
let memory: string | null = null;

function read(): string | null {
  try {
    return window.localStorage.getItem(KEY) ?? memory;
  } catch {
    return memory;
  }
}

function subscribe(onChange: () => void): () => void {
  listeners.add(onChange);
  window.addEventListener('storage', onChange);
  return () => {
    listeners.delete(onChange);
    window.removeEventListener('storage', onChange);
  };
}

function save(change: (p: MenuPrefs) => MenuPrefs): void {
  memory = JSON.stringify(change(parsePrefs(read())));
  try {
    window.localStorage.setItem(KEY, memory);
  } catch {
    // Remembered in memory only.
  }
  for (const listener of listeners) listener();
}

export const setGroupOpen = (label: string, open: boolean) =>
  save((p) => ({ ...p, groups: { ...p.groups, [label]: open } }));

export function useMenuPrefs(): MenuPrefs {
  return parsePrefs(useSyncExternalStore(subscribe, read, () => null));
}
