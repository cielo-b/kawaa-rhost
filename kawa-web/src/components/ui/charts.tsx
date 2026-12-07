import type { ReactNode } from 'react';

/**
 * Small dependency-free charts. They only draw what they are given: no
 * fetching, no sums. Every value is also written as text (in the row, the
 * title or the legend), so a chart is never the only way to read a number.
 */

export interface ChartRow {
  label: string;
  value: number;
}

/** Series colours, in order. All pass 3:1 against white and are told apart by the legend text too. */
const SERIES = ['bg-brand', 'bg-info', 'bg-warn', 'bg-accent', 'bg-ok', 'bg-muted'] as const;
const STROKES = ['stroke-brand', 'stroke-warn', 'stroke-danger', 'stroke-info'] as const;

/** Horizontal bars with the value at the end of each; best for names and categories. */
export function BarList({
  rows,
  format,
  label,
}: {
  rows: ChartRow[];
  format: (value: number) => string;
  /** What the chart is, for screen readers. */
  label: string;
}) {
  const max = Math.max(1, ...rows.map((r) => r.value));
  return (
    <ul aria-label={label} className="flex flex-col gap-2.5">
      {rows.map((r, i) => (
        <li key={r.label} className="text-sm">
          <div className="mb-1 flex justify-between gap-3">
            <span className="truncate text-ink">{r.label}</span>
            <span className="shrink-0 font-semibold text-ink">{format(r.value)}</span>
          </div>
          <div className="h-2.5 rounded-full bg-brand-soft" aria-hidden="true">
            <div
              className={`h-full rounded-full ${SERIES[i % SERIES.length]}`}
              style={{ width: `${Math.max(2, (r.value / max) * 100)}%` }}
            />
          </div>
        </li>
      ))}
    </ul>
  );
}

/** Vertical columns over time; each column's value is its tooltip and its screen-reader text. */
export function Columns({
  rows,
  format,
  label,
}: {
  rows: ChartRow[];
  format: (value: number) => string;
  label: string;
}) {
  const max = Math.max(1, ...rows.map((r) => r.value));
  return (
    <ul aria-label={label} className="flex h-44 items-end gap-1.5">
      {rows.map((r) => (
        <li
          key={r.label}
          title={`${r.label}: ${format(r.value)}`}
          className="flex h-full min-w-0 flex-1 flex-col justify-end gap-1 text-center"
        >
          <span className="sr-only">{`${r.label}: ${format(r.value)}`}</span>
          <div
            aria-hidden="true"
            className="w-full rounded-t-field bg-brand"
            style={{ height: `${Math.max(2, (r.value / max) * 85)}%` }}
          />
          <span aria-hidden="true" className="truncate text-[0.7rem] text-muted">
            {r.label}
          </span>
        </li>
      ))}
    </ul>
  );
}

export interface Slice {
  label: string;
  value: number;
  /** Index into the donut's colours; defaults to the slice's position. */
  tone?: number;
}

/** A ring split into slices, with the legend (name, amount, share) beside it. */
export function Donut({
  slices,
  format,
  centre,
  label,
}: {
  slices: Slice[];
  format: (value: number) => string;
  centre?: ReactNode;
  label: string;
}) {
  const total = slices.reduce((t, s) => t + s.value, 0);
  const r = 40;
  const circ = 2 * Math.PI * r;
  let offset = 0;
  return (
    <div className="flex flex-wrap items-center gap-5">
      <div className="relative size-36 shrink-0">
        <svg viewBox="0 0 100 100" role="img" aria-label={label} className="size-full -rotate-90">
          <circle
            cx="50"
            cy="50"
            r={r}
            fill="none"
            strokeWidth="14"
            className="stroke-brand-soft"
          />
          {total > 0
            ? slices.map((s, i) => {
                const len = (s.value / total) * circ;
                const el = (
                  <circle
                    key={s.label}
                    cx="50"
                    cy="50"
                    r={r}
                    fill="none"
                    strokeWidth="14"
                    strokeDasharray={`${len} ${circ - len}`}
                    strokeDashoffset={-offset}
                    className={STROKES[(s.tone ?? i) % STROKES.length]}
                  />
                );
                offset += len;
                return el;
              })
            : null}
        </svg>
        {centre ? (
          <div className="absolute inset-0 flex flex-col items-center justify-center text-center">
            {centre}
          </div>
        ) : null}
      </div>
      <ul className="flex min-w-40 flex-1 flex-col gap-2 text-sm">
        {slices.map((s, i) => (
          <li key={s.label} className="flex items-center gap-2">
            <span
              aria-hidden="true"
              className={`size-3 shrink-0 rounded-sm ${LEGEND[(s.tone ?? i) % LEGEND.length]}`}
            />
            <span className="flex-1 text-ink">{s.label}</span>
            <span className="font-semibold text-ink">{format(s.value)}</span>
            <span className="w-10 text-right text-muted">
              {total > 0 ? `${Math.round((s.value / total) * 100)}%` : '0%'}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

const LEGEND = ['bg-brand', 'bg-warn', 'bg-danger', 'bg-info'] as const;

/** One headline number with what it is, for the row above the charts. */
export function KpiTile({
  label,
  value,
  hint,
  tone = 'ink',
}: {
  label: string;
  value: ReactNode;
  hint?: string;
  tone?: 'ink' | 'danger' | 'warn' | 'ok';
}) {
  const colour = { ink: 'text-ink', danger: 'text-danger', warn: 'text-warn', ok: 'text-ok' }[tone];
  return (
    <div className="rounded-card border border-line bg-white p-4 shadow-sm">
      <p className="text-sm font-semibold text-muted">{label}</p>
      <p className={`mt-1 text-2xl font-bold ${colour}`}>{value}</p>
      {hint ? <p className="mt-0.5 text-sm text-muted">{hint}</p> : null}
    </div>
  );
}
