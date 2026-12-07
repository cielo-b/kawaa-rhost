import { describe, expect, it } from 'vitest';

import { coffeeTotals, oversightTabs, warningText } from './oversight';

describe('warningText', () => {
  it('says how many farmers have waited, how long and for how much', () => {
    expect(
      warningText(
        { kind: 'farmers_waiting', count: 1, amount: '6000.00', kg: null, days: 30 },
        'RWF',
      ),
    ).toBe('1 farmer has waited more than 30 days to be paid: 6,000 RWF.');
  });

  it('counts missing coffee in kilos', () => {
    expect(
      warningText(
        { kind: 'weight_losses', count: 3, amount: null, kg: '12.500', days: null },
        'RWF',
      ),
    ).toBe('3 loads lost more weight than allowed: 12.5 kg missing.');
  });
});

describe('coffeeTotals', () => {
  it('adds the grades of each form together', () => {
    const row = {
      grade_code: 'A',
      grade_name: 'A',
      bought_amount: '100',
      added_kg: '0',
      sold_kg: '0',
      stock_kg: '1',
    };
    expect(
      coffeeTotals([
        { ...row, coffee_form: 'cherry', bought_kg: '10' },
        { ...row, coffee_form: 'cherry', bought_kg: '5.5' },
        { ...row, coffee_form: 'green', bought_kg: '0' },
      ]),
    ).toEqual([
      { form: 'cherry', bought: 15.5, paid: 200, added: 0, sold: 0, stock: 2 },
      { form: 'green', bought: 0, paid: 100, added: 0, sold: 0, stock: 1 },
    ]);
  });
});

describe('oversightTabs', () => {
  const all = ['purchases_stock', 'farmers_members', 'prices_finance', 'statistics'] as const;
  const ids = (codes: string[], granted = [...all]) =>
    oversightTabs(granted, (c) => codes.includes(c)).map((t) => t.id);

  it('takes the detail away with its card', () => {
    expect(ids([])).toEqual(['report']);
    expect(ids(['oversight.finance.view'])).toEqual(['report', 'transactions']);
  });

  it('needs the names permission for the farmer register', () => {
    expect(ids(['oversight.members.view'])).toEqual(['report']);
    expect(ids(['oversight.members.view', 'oversight.records'])).toEqual(['report', 'farmers']);
  });

  it('shows nothing the regulator was not granted', () => {
    expect(ids(['oversight.coffee.view', 'oversight.finance.view'], ['statistics'])).toEqual([
      'report',
    ]);
  });
});

describe('minimum price warnings', () => {
  it('says how much less than the minimum was paid', () => {
    expect(
      warningText(
        { kind: 'paid_below_minimum', count: 2, amount: '1000.00', kg: '10.000', days: null },
        'RWF',
      ),
    ).toBe(
      '2 deliveries were bought below your minimum price: 10 kg, 1,000 RWF less than the minimum.',
    );
  });
});
