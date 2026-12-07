import { describe, expect, it } from 'vitest';

import { fileName, toCsv } from './csv';
import type { OversightReport } from './models';
import { reportRows } from './oversight-export';

describe('toCsv', () => {
  it('quotes what holds a comma or a quote', () => {
    expect(toCsv([['a,b', 'say "hi"', 'plain']])).toBe('"a,b","say ""hi""",plain');
  });

  it('keeps typed text from becoming a formula, and leaves negative numbers', () => {
    expect(toCsv([['=1+1', '@x', '-2500.00']])).toBe("'=1+1,'@x,-2500.00");
  });
});

describe('fileName', () => {
  it('makes a safe name', () => {
    expect(fileName('KOPAKAMA / Musanze', 'Season A')).toBe('kopakama-musanze-season-a.csv');
  });
});

describe('reportRows', () => {
  const empty: OversightReport = {
    currency: 'RWF',
    generated_at: '2026-12-02T10:00:00Z',
    warnings: [],
    farmer_payments: null,
    workers: null,
    finance: null,
    buyers: null,
    coffee: null,
    deliveries: null,
    members: null,
    structure: null,
  };

  it('writes only the cards that were given', () => {
    const titles = reportRows(
      { ...empty, workers: { paid: '1', owed: '2', workers_owed: 1, oldest_owed_on: null } },
      ['Coop'],
    ).map((r) => r[0]);
    expect(titles).toContain('Daily workers');
    expect(titles).not.toContain('Finance');
  });
});
