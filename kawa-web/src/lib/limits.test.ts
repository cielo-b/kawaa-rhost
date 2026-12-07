import { describe, expect, it } from 'vitest';

import { expenseSummary, stockSummary, weightSummary } from './limits';
import type { ExpenseSettings, StockTolerance, WeightTolerance } from './models';

const weight = (p: Partial<WeightTolerance>) =>
  ({ percent: '1', min_kg: null, max_kg: null, ...p }) as WeightTolerance;

describe('weightSummary', () => {
  it('says the percentage, and the floor and ceiling only when they are set', () => {
    expect(weightSummary(weight({}))).toBe('Two weighings may differ by 1% of the first weight.');
    expect(weightSummary(weight({ percent: '0.5', min_kg: '2', max_kg: '25' }))).toBe(
      'Two weighings may differ by 0.5% of the first weight, at least 2 kg, at most 25 kg.',
    );
  });
});

describe('stockSummary', () => {
  it('says how many kilos a count may be out by', () => {
    expect(stockSummary({ free_kg: '5.000' } as StockTolerance)).toBe(
      'A count may differ from the books by up to 5 kg without approval.',
    );
  });
});

describe('expenseSummary', () => {
  it('says so when everything needs approval', () => {
    expect(expenseSummary({ approval_limit: null, currency: 'RWF' } as ExpenseSettings)).toMatch(
      /needs approval/,
    );
  });

  it('names the amount when there is a limit', () => {
    const text = expenseSummary({ approval_limit: '50000.00', currency: 'RWF' } as ExpenseSettings);
    expect(text).toContain('50,000');
    expect(text).toContain('RWF');
  });
});
