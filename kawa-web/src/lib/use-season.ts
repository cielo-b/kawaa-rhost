'use client';

import { api } from './api';
import type { Session } from './models';
import { useQueryParam, setQueryParam } from './query-param';
import { useResource } from './resource';
import { currentSeason } from './seasons';

/**
 * Which buying season the screen is showing.
 *
 * Every pricing screen is about one season, so they all need the same three
 * things: the list to choose from, which one is chosen, and a way to change it.
 * The choice lives in the address bar (`?season=`) rather than in state, so a
 * price board can be bookmarked, sent to a colleague and reloaded onto the same
 * season — and so moving between the board, the proposals and the floor prices
 * can carry the season along in the link.
 *
 * With nothing in the URL it falls back to the season coffee is being bought in
 * (see `currentSeason`), which is what someone opening the dashboard mid-season
 * means. An id in the URL that is not in the list resolves to null rather than
 * to a different season: showing one season's prices under another's name would
 * be worse than showing none.
 */
export interface SeasonChoice {
  /** Every season, newest first, as the API orders them. */
  seasons: Session[];
  isLoading: boolean;
  error: unknown;
  /** The season being shown, or null while loading or if there are none. */
  selected: Session | null;
  /** Shows another season, and puts it in the address bar. */
  select: (id: string) => void;
  /** Reloads the list, for after a season was opened or closed. */
  reload: () => void;
}

export function useSeasonChoice(): SeasonChoice {
  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);
  const requested = useQueryParam('season');

  const selected = requested
    ? (seasons.value.find((s) => s.id === requested) ?? null)
    : currentSeason(seasons.value);

  return {
    seasons: seasons.value,
    isLoading: seasons.isLoading,
    error: seasons.error,
    selected,
    select: (id: string) => setQueryParam('season', id),
    reload: seasons.reload,
  };
}

/** The link to another pricing screen, keeping the season being shown. */
export function withSeason(path: string, seasonId: string | null): string {
  return seasonId ? `${path}?season=${seasonId}` : path;
}
