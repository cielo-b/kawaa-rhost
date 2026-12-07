'use client';

import type { Session } from '@/lib/models';
import { seasonLabel } from '@/lib/seasons';
import { labelFor, SESSION_STATUSES } from '@/lib/models';

/**
 * Which buying season a screen is showing.
 *
 * A select rather than tabs: a cooperative accumulates a season for every
 * harvest, and several can run at once, so this has to stay readable at twenty
 * entries. The status is in each option because a price board means something
 * different for a draft season than for one that is buying coffee.
 *
 * Presentational: the page owns the selection (see `useSeasonChoice`).
 */
export function SeasonPicker({
  seasons,
  selectedId,
  onSelect,
  label = 'Season',
}: {
  seasons: Session[];
  selectedId: string | null;
  onSelect: (id: string) => void;
  label?: string;
}) {
  return (
    <label className="flex items-center gap-2 text-sm">
      <span className="font-semibold text-ink">{label}</span>
      <select
        value={selectedId ?? ''}
        onChange={(e) => onSelect(e.target.value)}
        className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
      >
        {selectedId === null ? <option value="">Choose a season…</option> : null}
        {seasons.map((s) => (
          <option key={s.id} value={s.id}>
            {seasonLabel(s)} — {labelFor(SESSION_STATUSES, s.status)}
          </option>
        ))}
      </select>
    </label>
  );
}
