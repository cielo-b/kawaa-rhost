import { describe, expect, it } from 'vitest';

import { labourByDay, panelsFor, receivableSplit, spendByCategory, topRows } from './dashboard';
import type { Expense, LabourReport, StockReceivables } from './models';
import type { Permissions } from './nav';

function user(codes: string[], admin = false): Permissions {
  return {
    can: (c) => codes.includes(c),
    canAny: (...cs) => cs.some((c) => codes.includes(c)),
    canOrgWide: (c) => codes.includes(c),
    inAdminMode: admin,
    adminLevel: admin ? 'system' : null,
  };
}

describe('panelsFor', () => {
  it('gives an administrator only the organizations panel', () => {
    expect(panelsFor(user(['stock.read'], true))).toEqual(['organizations']);
  });
  it('follows permissions, not role names', () => {
    expect(panelsFor(user(['stock.read', 'labour.read']))).toEqual(['stock', 'labour']);
    expect(panelsFor(user(['payment.create', 'expense.view']))).toEqual([
      'farmerDebt',
      'expenses',
      'agents',
    ]);
    expect(panelsFor(user(['agent.read']))).not.toContain('agents');
    expect(panelsFor(user([]))).toEqual([]);
  });
});

describe('topRows', () => {
  it('folds the tail into Other', () => {
    const rows = 'abcdefgh'.split('').map((label, i) => ({ label, value: 10 - i }));
    const top = topRows(rows, 3);
    expect(top.map((r) => r.label)).toEqual(['a', 'b', 'Other']);
    expect(top[2]!.value).toBe(8 + 7 + 6 + 5 + 4 + 3);
  });
});

describe('spendByCategory', () => {
  it('ignores refused and cancelled expenses', () => {
    const e = (category_name: string, amount: string, status: Expense['status']) =>
      ({ category_name, amount, status }) as Expense;
    const rows = spendByCategory([
      e('Fuel', '100', 'approved'),
      e('Fuel', '50', 'pending'),
      e('Fuel', '900', 'rejected'),
      e('Rent', '30', 'cancelled'),
    ]);
    expect(rows).toEqual([{ label: 'Fuel', value: 15000 }]);
  });
});

describe('receivableSplit', () => {
  it('separates paid, owed and late', () => {
    const r = {
      total_paid: '40',
      total_outstanding: '60',
      total_overdue: '25',
    } as StockReceivables;
    expect(receivableSplit(r)).toEqual({ paid: 4000, current: 3500, overdue: 2500, total: 10000 });
  });
});

describe('labourByDay', () => {
  it('orders days oldest first', () => {
    const r = {
      days: [
        { work_date: '2026-11-03', cost: '5', workers: 1, closed: true },
        { work_date: '2026-11-01', cost: '9', workers: 1, closed: true },
      ],
    } as LabourReport;
    expect(labourByDay(r).map((d) => d.label)).toEqual(['11-01', '11-03']);
  });
});
