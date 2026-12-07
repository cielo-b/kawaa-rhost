import { describe, expect, it } from 'vitest';

import { SOURCE_OPTIONS, canDecide, groupPurposes, purposesFor, sourceLabel } from './cash-book';
import type { CashBookEntry, CashBookPurpose } from './models';

const purpose = (p: Partial<CashBookPurpose>) =>
  ({ id: p.code, name: p.code, money_account: null, ...p }) as CashBookPurpose;

const all: CashBookPurpose[] = [
  purpose({ code: '1000', name: 'Cash box', kind: 'asset', money_account: 'cash' }),
  purpose({ code: '1010', name: 'Bank', kind: 'asset', money_account: 'bank' }),
  purpose({ code: '4100', name: 'Grants', kind: 'income' }),
  purpose({ code: '3000', name: 'Capital', kind: 'equity' }),
  purpose({ code: '2300', name: 'Loans', kind: 'liability' }),
  purpose({ code: '6000', name: 'Electricity', kind: 'expense' }),
  purpose({ code: '5100', name: 'Sacks', kind: 'cost' }),
];
const codes = (ps: CashBookPurpose[]) => ps.map((p) => p.id);

describe('purposesFor', () => {
  it('never offers an expense for money coming in', () => {
    expect(codes(purposesFor('in', 'cash', all))).toEqual(['1010', '4100', '3000', '2300']);
  });

  it('never offers income or an expense for money going out', () => {
    expect(codes(purposesFor('out', 'cash', all))).toEqual(['1010', '3000', '2300', '5100']);
  });

  it('does not let money move to the account it is leaving', () => {
    expect(codes(purposesFor('out', 'bank', all))).not.toContain('1010');
    expect(codes(purposesFor('out', 'bank', all))).toContain('1000');
  });
});

describe('groupPurposes', () => {
  it('groups by what the accountant is looking for and drops empty groups', () => {
    const groups = groupPurposes(purposesFor('in', 'cash', all));
    expect(groups.map((g) => g.label)).toEqual([
      'Income',
      'Members and capital',
      'Loans and what is owed',
      'Move between accounts',
    ]);
    expect(groups[3]?.options[0]?.label).toBe('Move to or from Bank');
  });
});

describe('sourceLabel', () => {
  it('names where a movement came from and never hides an unknown one', () => {
    expect(sourceLabel('stock_sale_payment')).toBe('Buyer payment');
    expect(sourceLabel('some_new_thing')).toBe('some new thing');
  });

  it('names every source the books are posted from, so the journal can be filtered by each', () => {
    expect(SOURCE_OPTIONS.map((o) => o.value)).toEqual(
      expect.arrayContaining([
        'cash_book',
        'expense',
        'delivery',
        'labour_payment',
        'stock_sale',
        'stock_sale_payment',
        'agent_cash_float',
        'agent_settlement',
        'agent_commission',
        'transporter_payment',
        'farmer_cash_payment',
        'farmer_run',
        'farmer_run_accrual',
      ]),
    );
    expect(sourceLabel('stock_sale')).toBe('Sale');
  });
});

describe('canDecide', () => {
  const entry = (p: Partial<CashBookEntry>) =>
    ({ status: 'pending', recorded_by_id: 'u-acc', ...p }) as CashBookEntry;

  it('lets somebody else decide waiting cash out', () => {
    expect(canDecide(entry({}), { id: 'u-admin', canApprove: true })).toEqual({
      decide: true,
      approve: true,
      reject: true,
      ownReason: null,
    });
  });

  it('lets somebody who has approved reject but not approve again', () => {
    const waiting = entry({
      approval: {
        needed: 2,
        have: 1,
        voters: [{ id: 'u-admin', name: 'Admin' }],
        allowed: [],
        approvers: [],
      },
    });
    const r = canDecide(waiting, { id: 'u-admin', canApprove: true });
    expect(r).toMatchObject({ decide: true, approve: false, reject: true });
    expect(r.ownReason).toMatch(/one more person/);
  });

  it('offers nothing to somebody who is not on the list of approvers', () => {
    const waiting = entry({
      approval: {
        needed: 1,
        have: 0,
        voters: [],
        allowed: [{ id: 'u-x', name: 'Xavier' }],
        approvers: [],
      },
    });
    const r = canDecide(waiting, { id: 'u-admin', canApprove: true });
    expect(r).toMatchObject({ decide: false, approve: false, reject: false });
    expect(r.ownReason).toMatch(/Only Xavier/);
  });

  it('never lets the recorder decide their own, and says why', () => {
    const r = canDecide(entry({}), { id: 'u-acc', canApprove: true });
    expect(r.decide).toBe(false);
    expect(r.ownReason).toMatch(/somebody else/);
  });

  it('offers nothing once it is decided', () => {
    expect(
      canDecide(entry({ status: 'approved' }), { id: 'u-admin', canApprove: true }).decide,
    ).toBe(false);
  });
});
