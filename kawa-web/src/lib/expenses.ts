/**
 * Reading expenses: how one should look, and who may act on it.
 *
 * The API decides everything that matters; this only keeps the screen from offering what it would
 * refuse.
 */
import { sayOn } from './approvals';
import type { Expense, ExpenseCategory, ExpenseStatus } from './models';

export type ExpenseTone = 'ok' | 'warn' | 'danger' | 'info';

export function expenseTone(status: ExpenseStatus): ExpenseTone {
  switch (status) {
    case 'approved':
      return 'ok';
    case 'pending':
      return 'warn';
    case 'rejected':
      return 'danger';
    default:
      return 'info';
  }
}

/** What the signed-in user may do with one expense. */
export interface ExpenseActions {
  /** Approve or reject: it is waiting, and somebody else recorded it. */
  decide: boolean;
  /** Approve it: as `decide`, and this person has not approved it already and may. */
  approve: boolean;
  reject: boolean;
  cancel: boolean;
  /** Why deciding is not offered although it is waiting and the user may approve. */
  reason: string | null;
}

export function expenseActions(
  expense: Expense,
  user: { id: string | null; canApprove: boolean },
): ExpenseActions {
  const waiting = expense.status === 'pending';
  const own = user.id !== null && expense.recorded_by_id === user.id;
  const say = sayOn(expense.approval ?? null, user.id);
  const mayDecide = waiting && user.canApprove && !own;
  return {
    decide: mayDecide && (say.approve || say.reject),
    approve: mayDecide && say.approve,
    reject: mayDecide && say.reject,
    cancel: user.canApprove && (waiting || expense.status === 'approved'),
    reason:
      waiting && user.canApprove && own
        ? 'You recorded this one, so somebody else has to approve it.'
        : mayDecide
          ? say.why
          : null,
  };
}

/** A period's expenses added up by category, for the list's summary. Approved ones only. */
export function approvedTotal(expenses: Expense[]): number {
  return expenses
    .filter((e) => e.status === 'approved')
    .reduce((sum, e) => sum + Math.round(Number(e.amount) * 100), 0);
}

/** What to tell the Director after they ask for the usual kinds of expense. */
export function starterMessage(added: number): string {
  if (added === 0) return 'Every usual kind of expense was already there.';
  return added === 1 ? 'Added 1 usual kind of expense.' : `Added ${added} usual kinds of expense.`;
}

export type CategoryStatus = 'all' | 'active' | 'inactive';

/** The kinds of expense that match what was typed (a name or an account code, in any case) and the status. */
export function filterCategories(
  list: ExpenseCategory[],
  { search, status }: { search: string; status: CategoryStatus },
): ExpenseCategory[] {
  const q = search.trim().toLowerCase();
  return list.filter((c) => {
    if (status === 'active' && !c.active) return false;
    if (status === 'inactive' && c.active) return false;
    return q === '' || c.name.toLowerCase().includes(q) || c.account_code.toLowerCase().includes(q);
  });
}
