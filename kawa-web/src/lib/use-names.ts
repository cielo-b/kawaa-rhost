'use client';

import { api } from './api';
import type { PriceBoard } from './models';
import { useResource } from './resource';

/**
 * The real names of the sites and grades in a season, for the screens that
 * only get codes.
 *
 * A `Price` from the API carries `facility_code` and `grade_code` but neither
 * name, so a list of proposals would read "G at RWINYANA" where the user wrote
 * "Gold" and "Rwinyana". Both come from the season's own price board, which
 * carries the names and needs only `pricing.view` — exactly what these screens
 * already require. `/facilities` and `/grades` would each need a permission a
 * finance approver is not guaranteed to hold, and two more requests.
 *
 * Where a name is not known — the board has not arrived, or the row refers to
 * something since removed from the season — the resolvers answer with the code
 * they were given. A grade identified by its code is worse than one identified
 * by name, and far better than a blank.
 */
export interface BoardNames {
  /** The site's name, falling back to the code passed in. */
  siteName: (facilityId: string, code: string) => string;
  /** The grade's name, falling back to the code passed in. */
  gradeName: (gradeId: string, code: string) => string;
  isLoading: boolean;
}

/** One lookup over a board, or over nothing. */
function resolver(pairs: [string, string][]): (id: string, fallback: string) => string {
  const names = new Map(pairs);
  return (id, fallback) => names.get(id) ?? fallback;
}

/**
 * The lookups themselves, split out so they can be tested without a hook: the
 * fallback is the part worth pinning down.
 */
export function nameResolvers(board: PriceBoard | null): Omit<BoardNames, 'isLoading'> {
  return {
    siteName: resolver((board?.sites ?? []).map((s) => [s.facility_id, s.facility_name])),
    gradeName: resolver((board?.grades ?? []).map((g) => [g.id, g.name])),
  };
}

export function useBoardNames(seasonId: string | null): BoardNames {
  const board = useResource<PriceBoard | null>(
    () =>
      seasonId ? api.get<PriceBoard>(`/sessions/${seasonId}/price-board`) : Promise.resolve(null),
    null,
    [seasonId],
  );

  return { ...nameResolvers(board.value), isLoading: board.isLoading };
}
