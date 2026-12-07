import { describe, expect, it } from 'vitest';

import {
  approvedTotal,
  filterCategories,
  expenseActions,
  expenseTone,
  starterMessage,
} from './expenses';
import type { Expense, ExpenseCategory } from './models';

const expense = (p: Partial<Expense>) =>
  ({ status: 'pending', amount: '1000.00', recorded_by_id: 'u-clerk', ...p }) as Expense;

describe('expenseTone', () => {
  it('reads the status', () => {
    expect(expenseTone('approved')).toBe('ok');
    expect(expenseTone('pending')).toBe('warn');
    expect(expenseTone('rejected')).toBe('danger');
    expect(expenseTone('cancelled')).toBe('info');
  });
});

describe('expenseActions', () => {
  const approver = { id: 'u-acc', canApprove: true };

  it('lets somebody else decide a waiting expense', () => {
    expect(expenseActions(expense({}), approver)).toMatchObject({
      decide: true,
      cancel: true,
      reason: null,
    });
  });

  it('never lets the recorder decide their own, and says why', () => {
    const a = expenseActions(expense({}), { id: 'u-clerk', canApprove: true });
    expect(a.decide).toBe(false);
    expect(a.reason).toMatch(/somebody else/);
  });

  it('offers nothing without the approve permission', () => {
    expect(expenseActions(expense({}), { id: 'u-clerk', canApprove: false })).toEqual({
      decide: false,
      approve: false,
      reject: false,
      cancel: false,
      reason: null,
    });
  });

  it('stops somebody approving twice, and keeps off anybody not on the list', () => {
    const voted = expense({
      approval: {
        needed: 2,
        have: 1,
        voters: [{ id: 'u-1', name: 'Ann' }],
        allowed: [],
        approvers: [],
      },
    });
    expect(expenseActions(voted, { id: 'u-1', canApprove: true })).toMatchObject({
      approve: false,
      reject: true,
    });
    const listed = expense({
      approval: {
        needed: 1,
        have: 0,
        voters: [],
        allowed: [{ id: 'u-2', name: 'Ben' }],
        approvers: [],
      },
    });
    expect(expenseActions(listed, { id: 'u-1', canApprove: true })).toMatchObject({
      decide: false,
      approve: false,
      reject: false,
    });
    expect(expenseActions(listed, { id: 'u-2', canApprove: true }).approve).toBe(true);
  });

  it('cancels an approved expense but not a rejected or cancelled one', () => {
    expect(expenseActions(expense({ status: 'approved' }), approver)).toMatchObject({
      decide: false,
      cancel: true,
    });
    expect(expenseActions(expense({ status: 'rejected' }), approver).cancel).toBe(false);
    expect(expenseActions(expense({ status: 'cancelled' }), approver).cancel).toBe(false);
  });
});

describe('approvedTotal', () => {
  it('adds only the approved ones, in cents', () => {
    expect(
      approvedTotal([
        expense({ status: 'approved', amount: '100.50' }),
        expense({ status: 'approved', amount: '0.25' }),
        expense({ status: 'pending', amount: '999.00' }),
        expense({ status: 'cancelled', amount: '5.00' }),
      ]),
    ).toBe(10075);
  });
});

describe('starterMessage', () => {
  it('says what was added, and says so when nothing was', () => {
    expect(starterMessage(0)).toMatch(/already there/);
    expect(starterMessage(1)).toBe('Added 1 usual kind of expense.');
    expect(starterMessage(16)).toBe('Added 16 usual kinds of expense.');
  });
});

describe('filterCategories', () => {
  const c = (name: string, account_code: string, active: boolean) =>
    ({ name, account_code, active }) as ExpenseCategory;
  const list = [
    c('Fuel', '6100', true),
    c('Repairs', '6200', false),
    c('Electricity', '6300', true),
  ];

  it('matches a name or an account code in any case', () => {
    expect(filterCategories(list, { search: ' FUE ', status: 'all' }).map((x) => x.name)).toEqual([
      'Fuel',
    ]);
    expect(filterCategories(list, { search: '6200', status: 'all' }).map((x) => x.name)).toEqual([
      'Repairs',
    ]);
  });
  it('filters by whether it is in use', () => {
    expect(filterCategories(list, { search: '', status: 'inactive' }).map((x) => x.name)).toEqual([
      'Repairs',
    ]);
    expect(filterCategories(list, { search: '', status: 'active' })).toHaveLength(2);
  });
});
