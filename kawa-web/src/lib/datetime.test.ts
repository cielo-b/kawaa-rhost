import { describe, expect, it } from 'vitest';

import { isPlainDate, plainDate, toRfc3339 } from './datetime';

describe('toRfc3339', () => {
  it('turns what a datetime input gives into what the API reads', () => {
    // Read in the browser's zone, so the result is a real instant; the test
    // only asserts it round-trips, not which offset the machine is on.
    const result = toRfc3339('2026-03-01T08:00');
    expect(result).not.toBeNull();
    expect(new Date(result!).getTime()).toBe(new Date('2026-03-01T08:00').getTime());
    expect(result).toMatch(/Z$/);
  });

  it('accepts a value that already carries a zone', () => {
    expect(toRfc3339('2026-03-01T08:00:00Z')).toBe('2026-03-01T08:00:00.000Z');
  });

  it('answers null rather than throwing on something that is not a date', () => {
    // This is the whole point: `new Date('tomorrow').toISOString()` throws, and
    // inside a submit handler that is an unhandled rejection and a dead form.
    expect(toRfc3339('tomorrow')).toBeNull();
    expect(toRfc3339('2026-13-45')).toBeNull();
    expect(toRfc3339('')).toBeNull();
    expect(toRfc3339('   ')).toBeNull();
  });
});

describe('isPlainDate', () => {
  it('accepts a real day', () => {
    expect(isPlainDate('2026-03-01')).toBe(true);
    expect(isPlainDate('2026-07-31')).toBe(true);
    // 2028 is a leap year, so the 29th of February exists.
    expect(isPlainDate('2028-02-29')).toBe(true);
  });

  it('refuses a day that only looks like one', () => {
    // The shape is right and the day is not: JavaScript would roll these into
    // the next month, and the API answers "day out of range".
    expect(isPlainDate('2026-02-31')).toBe(false);
    expect(isPlainDate('2026-04-31')).toBe(false);
    expect(isPlainDate('2026-02-29')).toBe(false);
    expect(isPlainDate('2026-13-01')).toBe(false);
  });

  it('refuses anything that is not a plain date', () => {
    expect(isPlainDate('2026-3-1')).toBe(false);
    expect(isPlainDate('2026-03-01T08:00')).toBe(false);
    expect(isPlainDate('')).toBe(false);
  });
});

describe('plainDate, as a form rule', () => {
  const rule = plainDate('Use a real date.');

  it('passes a real date and fails one that moved', () => {
    expect(rule('2026-03-01')).toBeNull();
    expect(rule('2026-02-31')).toEqual({ kind: 'pattern', message: 'Use a real date.' });
  });

  it('passes an empty value, so an optional date is not an error until filled', () => {
    expect(rule('')).toBeNull();
    expect(rule('  ')).toBeNull();
  });

  it('is not a required rule, so it does not make the field mandatory', () => {
    // `useForm` reads `kind === 'required'` to decide whether to show
    // "(optional)" beside a label.
    expect(rule.kind).not.toBe('required');
  });

  it('falls back to the shared wording when given no message', () => {
    expect(plainDate()('2026-02-31')).toEqual({ kind: 'pattern' });
  });
});
