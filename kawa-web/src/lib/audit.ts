/**
 * Reading an audit entry as a change.
 *
 * The API stores whatever each action chose to record, so there is no one shape.
 * Three conventions say "this is what it was, and this is what it became":
 *
 *   { before: {…}, after: {…} }      a record, field by field
 *   { from: x, to: y }               one value
 *   { status_before, status_after }  a status
 *
 * Anything else is shown as what was recorded, without a comparison: inventing
 * a "before" the log never kept would be worse than saying nothing.
 */
import type { AuditEntry } from './models';

export interface Change {
  field: string;
  before: unknown;
  after: unknown;
  changed: boolean;
  /** For two numbers: after − before, as text with a sign. */
  difference: string | null;
}

const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);

const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);

/** The numeric difference, kept to the larger number of decimals the two values had. */
export function differenceOf(before: unknown, after: unknown): string | null {
  const num = (v: unknown) =>
    typeof v === 'number'
      ? v
      : typeof v === 'string' && /^-?\d+(\.\d+)?$/.test(v)
        ? Number(v)
        : null;
  const a = num(before);
  const b = num(after);
  if (a === null || b === null || a === b) return null;
  const decimals = (v: unknown) => (typeof v === 'string' ? (v.split('.')[1]?.length ?? 0) : 0);
  const delta = b - a;
  const places = Math.max(decimals(before), decimals(after));
  const text = Math.abs(delta).toLocaleString('en-US', {
    minimumFractionDigits: places,
    maximumFractionDigits: places,
  });
  return `${delta > 0 ? '+' : '−'}${text}`;
}

function change(field: string, before: unknown, after: unknown): Change {
  return {
    field,
    before,
    after,
    changed: !same(before, after),
    difference: differenceOf(before, after),
  };
}

/** The two sides of a record, field by field. */
function fieldChanges(before: Record<string, unknown>, after: Record<string, unknown>): Change[] {
  const fields = [...new Set([...Object.keys(before), ...Object.keys(after)])];
  return fields.map((f) => change(f, before[f], after[f]));
}

/** The comparison an entry carries, or null when it recorded none. */
export function changesOf(entry: Pick<AuditEntry, 'data'>): Change[] | null {
  const d: Record<string, unknown> = entry.data;
  const has = (k: string) => Object.hasOwn(d, k);
  const [before, after] = [d['before'], d['after']];
  if (isRecord(before) && isRecord(after)) return fieldChanges(before, after);
  if (has('status_before') && has('status_after')) {
    return [change('status', d['status_before'], d['status_after'])];
  }
  if (has('from') && has('to')) {
    const [from, to] = [d['from'], d['to']];
    if (isRecord(from) && isRecord(to)) return fieldChanges(from, to);
    return [change('value', from, to)];
  }
  return null;
}

/** The rest of what was recorded: everything the comparison did not use. */
export function detailsOf(entry: Pick<AuditEntry, 'data'>): [string, unknown][] {
  const used = new Set(['before', 'after', 'status_before', 'status_after', 'from', 'to']);
  const compared = changesOf(entry) !== null;
  return Object.entries(entry.data).filter(([k]) => !compared || !used.has(k));
}

/** A value as it reads in a table cell. */
export function showValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '—';
  if (typeof v === 'string') return v;
  if (typeof v === 'number' || typeof v === 'boolean') return String(v);
  return JSON.stringify(v);
}

/** `dispatch.correct_receipt` as "Dispatch · correct receipt". */
export function actionLabel(action: string): string {
  const [area, ...rest] = action.split('.');
  const words = (s: string) => s.replace(/[_-]+/g, ' ');
  const head = words(area ?? '');
  return rest.length > 0
    ? `${head.charAt(0).toUpperCase()}${head.slice(1)} · ${words(rest.join(' '))}`
    : `${head.charAt(0).toUpperCase()}${head.slice(1)}`;
}
