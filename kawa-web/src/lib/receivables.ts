/**
 * Reading what buyers owe for coffee a station sold.
 *
 * The API adds the sales and payments up; this only decides how a sale should
 * look and what may be done to it.
 */
import type { StockReceivable, StockReceivables } from './models';

export type SaleShow = 'all' | 'open' | 'overdue' | 'paid';

export const SALE_SHOW_OPTIONS: { value: SaleShow; label: string }[] = [
  { value: 'all', label: 'All sales' },
  { value: 'open', label: 'Still owed' },
  { value: 'overdue', label: 'Late' },
  { value: 'paid', label: 'Paid in full' },
];

/** How a sale's status reads on screen (a Tag kind). */
export function saleTone(status: StockReceivable['status']): 'ok' | 'warn' | 'danger' {
  return status === 'paid' ? 'ok' : status === 'partly_paid' ? 'warn' : 'danger';
}

/** The payments that count: a cancelled one stays listed but is not money received. */
export function livePayments(sale: StockReceivable) {
  return sale.payments.filter((p) => p.voided_at === null);
}

/** Whether another payment can be recorded: something is still owed. */
export function canTakePayment(sale: StockReceivable): boolean {
  return sale.status !== 'paid';
}

/** How a sale's due date reads, and how loudly. Nothing is said for a sale that has been paid. */
export function dueText(
  sale: Pick<StockReceivable, 'status' | 'due_on' | 'overdue' | 'overdue_days'>,
  today: string = new Date().toISOString().slice(0, 10),
): { text: string; tone: 'danger' | 'warn' | 'info' | 'ok' } | null {
  if (sale.status === 'paid') return null;
  if (sale.overdue) {
    const n = sale.overdue_days;
    return { text: n === 1 ? '1 day late' : `${n} days late`, tone: 'danger' };
  }
  if (sale.due_on === null) return { text: 'No date agreed', tone: 'info' };
  if (sale.due_on === today) return { text: 'Due today', tone: 'warn' };
  const days = Math.round((Date.parse(sale.due_on) - Date.parse(today)) / 86_400_000);
  return {
    text: days === 1 ? 'Due tomorrow' : `Due in ${days} days`,
    tone: days <= 7 ? 'warn' : 'ok',
  };
}

const addAmount = (a: string, b: string): string => (Number(a) + Number(b)).toFixed(2);

/** Several stations' sales as one list with the totals added, newest sale first. */
export function mergeReceivables(list: StockReceivables[]): StockReceivables {
  const first = list[0];
  const sum = (pick: (r: StockReceivables) => string) =>
    list.reduce((t, r) => addAmount(t, pick(r)), '0');
  return {
    facility_id: '',
    currency: first?.currency ?? 'RWF',
    items: list.flatMap((r) => r.items).sort((a, b) => b.at.localeCompare(a.at)),
    total_amount: sum((r) => r.total_amount),
    total_paid: sum((r) => r.total_paid),
    total_outstanding: sum((r) => r.total_outstanding),
    total_overdue: sum((r) => r.total_overdue),
    overdue_sales: list.reduce((t, r) => t + r.overdue_sales, 0),
    owed_without_due_date: sum((r) => r.owed_without_due_date),
    unpriced_sales: list.reduce((t, r) => t + r.unpriced_sales, 0),
  };
}
