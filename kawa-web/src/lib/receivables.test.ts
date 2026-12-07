import { describe, expect, it } from 'vitest';

import {
  SALE_SHOW_OPTIONS,
  canTakePayment,
  dueText,
  livePayments,
  mergeReceivables,
  saleTone,
} from './receivables';
import type { StockReceivable, StockReceivables } from './models';

const sale = (p: Partial<StockReceivable>) =>
  ({ status: 'unpaid', payments: [], ...p }) as StockReceivable;

describe('receivables', () => {
  it('colours a sale by how far it is paid', () => {
    expect(saleTone('paid')).toBe('ok');
    expect(saleTone('partly_paid')).toBe('warn');
    expect(saleTone('unpaid')).toBe('danger');
  });

  it('takes a payment until the sale is paid in full', () => {
    expect(canTakePayment(sale({ status: 'unpaid' }))).toBe(true);
    expect(canTakePayment(sale({ status: 'partly_paid' }))).toBe(true);
    expect(canTakePayment(sale({ status: 'paid' }))).toBe(false);
  });

  it('leaves out cancelled payments', () => {
    const live = { id: 'a', voided_at: null };
    const gone = { id: 'b', voided_at: '2026-11-27T10:00:00Z' };
    const s = sale({ payments: [live, gone] as StockReceivable['payments'] });
    expect(livePayments(s).map((p) => p.id)).toEqual(['a']);
  });
});

describe('dueText', () => {
  const sale = (p: Partial<StockReceivable>) =>
    ({ status: 'unpaid', due_on: null, overdue: false, overdue_days: 0, ...p }) as StockReceivable;
  const today = '2026-11-30';

  it('says nothing about a sale that has been paid', () => {
    expect(dueText(sale({ status: 'paid', due_on: '2026-10-01' }), today)).toBeNull();
  });

  it('says how late a sale is, loudly', () => {
    expect(dueText(sale({ overdue: true, overdue_days: 12, due_on: '2026-11-18' }), today)).toEqual(
      { text: '12 days late', tone: 'danger' },
    );
    expect(
      dueText(sale({ overdue: true, overdue_days: 1, due_on: '2026-11-29' }), today)?.text,
    ).toBe('1 day late');
  });

  it('says so when no date was agreed, rather than leaving it blank', () => {
    expect(dueText(sale({}), today)).toEqual({ text: 'No date agreed', tone: 'info' });
  });

  it('counts the days to a date still to come, and warns in the last week', () => {
    expect(dueText(sale({ due_on: today }), today)).toEqual({ text: 'Due today', tone: 'warn' });
    expect(dueText(sale({ due_on: '2026-12-01' }), today)?.text).toBe('Due tomorrow');
    expect(dueText(sale({ due_on: '2026-12-05' }), today)).toEqual({
      text: 'Due in 5 days',
      tone: 'warn',
    });
    expect(dueText(sale({ due_on: '2026-12-30' }), today)).toEqual({
      text: 'Due in 30 days',
      tone: 'ok',
    });
  });

  it('keeps a late filter among the choices', () => {
    expect(SALE_SHOW_OPTIONS.map((o) => o.value)).toEqual(['all', 'open', 'overdue', 'paid']);
  });
});

describe('mergeReceivables', () => {
  const one = (id: string, at: string, amount: string): StockReceivables => ({
    facility_id: id,
    currency: 'RWF',
    items: [sale({ id: `s-${id}`, at })],
    total_amount: amount,
    total_paid: '0.00',
    total_outstanding: amount,
    total_overdue: '0.00',
    overdue_sales: 1,
    owed_without_due_date: '0.00',
    unpriced_sales: 0,
  });

  it('adds the totals and lists the newest sale first', () => {
    const m = mergeReceivables([
      one('a', '2026-01-01T00:00:00Z', '100.00'),
      one('b', '2026-02-01T00:00:00Z', '50.50'),
    ]);
    expect(m.total_amount).toBe('150.50');
    expect(m.overdue_sales).toBe(2);
    expect(m.items.map((s) => s.id)).toEqual(['s-b', 's-a']);
  });
});
