/**
 * The cash book: what an entry can be for, and how to name where a movement came from.
 *
 * The API decides what is allowed; this keeps the form from offering what makes no sense, such as
 * an expense account for money coming in.
 */
import { sayOn } from './approvals';
import type { CashBookAccount, CashBookEntry, CashBookPurpose } from './models';

export type Direction = 'in' | 'out';

const KIND_LABELS: Record<CashBookPurpose['kind'], string> = {
  asset: 'Move between accounts',
  liability: 'Loans and what is owed',
  equity: 'Members and capital',
  income: 'Income',
  cost: 'Cost of the coffee',
  expense: 'Expenses',
};

/** The groups the form shows, in the order an accountant looks for them. */
const ORDER: CashBookPurpose['kind'][] = [
  'income',
  'equity',
  'liability',
  'expense',
  'cost',
  'asset',
];

/**
 * What the money can be for, given which way it moves and which account it moves through. Money in
 * is never an expense, money out is never income, and money cannot move to the account it is
 * leaving.
 */
export function purposesFor(
  direction: Direction,
  account: CashBookAccount,
  purposes: CashBookPurpose[],
): CashBookPurpose[] {
  return purposes.filter((p) => {
    if (p.money_account === account) return false;
    if (direction === 'in') return p.kind !== 'expense' && p.kind !== 'cost';
    // An expense is recorded on the Expenses page, so it has its category, site, supplier and
    // approval; here money out is for what has no screen of its own.
    return p.kind !== 'income' && p.kind !== 'expense';
  });
}

export interface PurposeGroup {
  label: string;
  options: { value: string; label: string }[];
}

export function groupPurposes(purposes: CashBookPurpose[]): PurposeGroup[] {
  return ORDER.map((kind) => ({
    label: KIND_LABELS[kind],
    options: purposes
      .filter((p) => p.kind === kind)
      .map((p) => ({
        value: p.id,
        label: p.money_account ? `Move to or from ${p.name}` : `${p.name}`,
      })),
  })).filter((g) => g.options.length > 0);
}

/** What caused an entry in the books, in words. Every source the system posts from is here. */
const SOURCES: Record<string, string> = {
  cash_book: 'Cash book',
  expense: 'Expense',
  delivery: 'Coffee bought',
  farmer_cash_payment: 'Farmer paid in cash',
  farmer_run: 'Farmers paid',
  farmer_run_accrual: 'Second payment',
  agent_commission: 'Agent commission',
  agent_cash_float: 'Agent float',
  agent_settlement: 'Agent statement',
  transporter_payment: 'Transporter',
  labour_payment: 'Daily workers',
  stock_sale: 'Sale',
  stock_sale_payment: 'Buyer payment',
};

/** The sources, as choices for a filter, in the order above. */
export const SOURCE_OPTIONS: { value: string; label: string }[] = Object.entries(SOURCES).map(
  ([value, label]) => ({ value, label }),
);

/** Where a movement came from, in words. Unknown sources show as they are, never hidden. */
export function sourceLabel(sourceType: string): string {
  return SOURCES[sourceType] ?? sourceType.replace(/_/g, ' ');
}

/** Whether the entry is cash out waiting for somebody else, and who may decide it. */
export function canDecide(
  entry: CashBookEntry,
  user: { id: string | null; canApprove: boolean },
): { decide: boolean; approve: boolean; reject: boolean; ownReason: string | null } {
  const waiting = entry.status === 'pending';
  const own = user.id !== null && entry.recorded_by_id === user.id;
  const say = sayOn(entry.approval ?? null, user.id);
  const mayDecide = waiting && user.canApprove && !own;
  return {
    decide: mayDecide && (say.approve || say.reject),
    approve: mayDecide && say.approve,
    reject: mayDecide && say.reject,
    ownReason:
      waiting && user.canApprove && own
        ? 'You recorded this one, so somebody else has to approve it.'
        : mayDecide
          ? say.why
          : null,
  };
}
