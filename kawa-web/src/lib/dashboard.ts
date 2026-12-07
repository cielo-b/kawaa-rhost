/**
 * What the home dashboard shows, and the sums behind its charts.
 *
 * Which panels a user gets is decided from permissions, never role names, the
 * same rule the menu and the API follow (see nav.ts). A custom role therefore
 * gets exactly the panels its permissions justify.
 *
 * Amounts arrive as decimal strings and are added as cents, as the other
 * screens do; kilos are plain numbers because they are never paid out.
 */
import type {
  Expense,
  FarmerOwed,
  LabourReport,
  Organization,
  StockOnHand,
  StockReceivables,
} from './models';
import type { Permissions } from './nav';
import { parseAmount } from './money';

export type PanelId =
  | 'stock'
  | 'sales'
  | 'receivables'
  | 'expenses'
  | 'farmerDebt'
  | 'labour'
  | 'farmers'
  | 'agents'
  | 'organizations';

/** The panels this user may see, in the order they are drawn. */
export function panelsFor(session: Permissions): PanelId[] {
  if (session.inAdminMode) return ['organizations'];
  const out: PanelId[] = [];
  if (session.canAny('stock.price.view', 'stock.price.set', 'stock.payment.record')) {
    out.push('sales', 'receivables');
  }
  // What farmers are owed is the cooperative's, so a site's role does not open it.
  if (['payment.create', 'payment.approve', 'payment.execute'].some(session.canOrgWide))
    out.push('farmerDebt');
  if (session.canAny('expense.view', 'expense.record', 'expense.approve')) out.push('expenses');
  if (session.can('stock.read')) out.push('stock');
  if (session.can('labour.read')) out.push('labour');
  if (session.can('farmer.read')) out.push('farmers');
  if (session.canAny('cash.count', 'cash.float.issue', 'payment.create', 'cash.reimburse.approve'))
    out.push('agents');
  return out;
}

export interface Row {
  label: string;
  value: number;
}

const cents = (v: string) => parseAmount(v) ?? 0;

/** Largest first, the tail folded into "Other" so a chart never has dozens of bars. */
export function topRows(rows: Row[], keep = 6): Row[] {
  const sorted = rows.filter((r) => r.value > 0).sort((a, b) => b.value - a.value);
  if (sorted.length <= keep) return sorted;
  const rest = sorted.slice(keep - 1).reduce((t, r) => t + r.value, 0);
  return [...sorted.slice(0, keep - 1), { label: 'Other', value: rest }];
}

/** Money spent per category; refused and cancelled expenses were never spent. */
export function spendByCategory(expenses: Expense[]): Row[] {
  const by = new Map<string, number>();
  for (const e of expenses) {
    if (e.status === 'rejected' || e.status === 'cancelled') continue;
    by.set(e.category_name, (by.get(e.category_name) ?? 0) + cents(e.amount));
  }
  return topRows([...by].map(([label, value]) => ({ label, value })));
}

/** Kilos held per grade, across the stations given. */
export function stockByGrade(stocks: StockOnHand[]): Row[] {
  const by = new Map<string, number>();
  for (const s of stocks) {
    for (const l of s.lines) {
      const label = l.grade_name ?? 'No grade';
      by.set(label, (by.get(label) ?? 0) + Number(l.kg));
    }
  }
  return topRows([...by].map(([label, value]) => ({ label, value })));
}

export interface ReceivableSplit {
  paid: number;
  /** Owed and not yet late. */
  current: number;
  overdue: number;
  total: number;
}

/** What buyers have paid, what is owed in time, and what is late; in cents. */
export function receivableSplit(r: StockReceivables | null): ReceivableSplit {
  if (!r) return { paid: 0, current: 0, overdue: 0, total: 0 };
  const paid = cents(r.total_paid);
  const outstanding = cents(r.total_outstanding);
  const overdue = Math.min(cents(r.total_overdue), outstanding);
  return { paid, current: outstanding - overdue, overdue, total: paid + outstanding };
}

/** Farmers owed the most, biggest first, by the amount in cents. */
export function topOwed(owed: FarmerOwed[], keep = 6): Row[] {
  return topRows(
    owed.map((o) => ({ label: o.full_name, value: cents(o.owed) })),
    keep,
  );
}

export function totalOwed(owed: FarmerOwed[]): number {
  return owed.reduce((t, o) => t + cents(o.owed), 0);
}

/** Labour cost per worked day, oldest first, for a column chart. */
export function labourByDay(r: LabourReport | null): Row[] {
  if (!r) return [];
  return [...r.days]
    .sort((a, b) => a.work_date.localeCompare(b.work_date))
    .map((d) => ({ label: d.work_date.slice(5), value: cents(d.cost) }));
}

/** Counts of anything by a label, biggest first. */
export function countBy<T>(items: T[], label: (item: T) => string): Row[] {
  const by = new Map<string, number>();
  for (const i of items) by.set(label(i), (by.get(label(i)) ?? 0) + 1);
  return [...by].map(([l, value]) => ({ label: l, value })).sort((a, b) => b.value - a.value);
}

export function organizationsByStatus(orgs: Organization[]): Row[] {
  return countBy(orgs, (o) => o.status[0]!.toUpperCase() + o.status.slice(1));
}
