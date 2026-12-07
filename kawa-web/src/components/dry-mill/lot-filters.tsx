'use client';

import { LOT_STATUS, NO_LOT_FILTERS, type LotFilters } from '@/lib/milling';

const FIELD = 'rounded-field border border-line bg-white px-3 py-2 text-sm text-ink';

export function LotFilterBar({
  value,
  onChange,
}: {
  value: LotFilters;
  onChange: (filters: LotFilters) => void;
}) {
  const set = (patch: Partial<LotFilters>) => onChange({ ...value, ...patch });
  const filtering = Object.values(value).some(Boolean);
  return (
    <div className="flex flex-wrap items-center gap-3">
      <label className="min-w-56 flex-1">
        <span className="sr-only">Search client coffee</span>
        <input
          type="search"
          value={value.search}
          onChange={(e) => set({ search: e.target.value })}
          placeholder="Search client, lot, contact or address…"
          className={`${FIELD} w-full`}
        />
      </label>
      <label>
        <span className="sr-only">Status</span>
        <select
          value={value.status}
          onChange={(e) => set({ status: e.target.value })}
          className={FIELD}
        >
          <option value="">Any status</option>
          {Object.entries(LOT_STATUS).map(([code, label]) => (
            <option key={code} value={code}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <label>
        <span className="sr-only">Payment</span>
        <select
          value={value.payment}
          onChange={(e) => set({ payment: e.target.value as LotFilters['payment'] })}
          className={FIELD}
        >
          <option value="">Owing or paid</option>
          <option value="owing">Owing</option>
          <option value="paid">Paid in full</option>
        </select>
      </label>
      <label className="flex items-center gap-1.5 text-sm text-muted">
        From
        <input
          type="date"
          value={value.from}
          max={value.to || undefined}
          onChange={(e) => set({ from: e.target.value })}
          className={FIELD}
        />
      </label>
      <label className="flex items-center gap-1.5 text-sm text-muted">
        To
        <input
          type="date"
          value={value.to}
          min={value.from || undefined}
          onChange={(e) => set({ to: e.target.value })}
          className={FIELD}
        />
      </label>
      {filtering ? (
        <button
          type="button"
          onClick={() => onChange(NO_LOT_FILTERS)}
          className="text-sm font-semibold text-brand-dark underline"
        >
          Clear filters
        </button>
      ) : null}
    </div>
  );
}
