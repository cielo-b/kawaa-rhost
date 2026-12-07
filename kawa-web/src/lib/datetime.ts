/**
 * Turning what someone typed into the timestamps the API reads.
 *
 * The API takes RFC 3339 (`2026-03-01T08:00:00Z`) for a moment and a plain date
 * (`2026-03-01`) for a day. `new Date(...).toISOString()` is the obvious way to
 * produce the first, and it *throws* on an unparseable value — inside a submit
 * handler that means an unhandled rejection and a form that silently does
 * nothing. So the conversion answers null instead, and the caller turns that
 * into an error on the field.
 */
import type { Rule, ValidationError } from './form';

/**
 * A local date and time (`2026-03-01T08:00`, as a datetime input gives it) as
 * RFC 3339, or null when it is not a date.
 *
 * The value is read in the browser's own zone, which is what the user meant: a
 * price in force from eight in the morning means eight where the cooperative
 * is.
 */
export function toRfc3339(local: string): string | null {
  const trimmed = local.trim();
  if (trimmed === '') return null;
  const parsed = new Date(trimmed);
  if (Number.isNaN(parsed.getTime())) return null;
  return parsed.toISOString();
}

/** Whether a string is a plain date, as the API wants for a season's days. */
export function isPlainDate(value: string): boolean {
  const trimmed = value.trim();
  if (!/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) return false;
  const parsed = new Date(`${trimmed}T00:00:00Z`);
  if (Number.isNaN(parsed.getTime())) return false;
  // `new Date('2026-02-31T00:00:00Z')` is a real date in March, so round-trip
  // it: a day that moved was never that day.
  return parsed.toISOString().startsWith(trimmed);
}

/**
 * A form rule for a plain date, for the season's start and end.
 *
 * `pattern` alone is not enough: `2026-02-31` has the right shape and is not a
 * day. The API refuses it ("day out of range"), so catching it here is the
 * difference between a clear message and a rejected request.
 *
 * Like every rule but `required`, it passes on an empty value, so an optional
 * date is not an error until it is filled in wrongly.
 */
export function plainDate(message?: string): Rule {
  const check = (value: string): ValidationError | null =>
    value.trim() === '' || isPlainDate(value)
      ? null
      : { kind: 'pattern', ...(message === undefined ? {} : { message }) };
  check.kind = 'pattern';
  return check;
}

/** A date as the `YYYY-MM-DD` a date input holds, in the browser's own time zone. */
export function dateInput(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** The range ending today and covering the last `days` days, today included. */
export function lastDays(days: number, today: Date = new Date()): { from: string; to: string } {
  const start = new Date(today.getFullYear(), today.getMonth(), today.getDate() - (days - 1));
  return { from: dateInput(start), to: dateInput(today) };
}

/** Whether a moment falls on a day inside the range (both ends included, either may be empty). */
export function inRange(iso: string | null | undefined, from: string, to: string): boolean {
  if (!iso) return false;
  const day = dateInput(new Date(iso));
  return (!from || day >= from) && (!to || day <= to);
}
