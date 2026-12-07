/** The loan register. */
import type { Loan } from './models';

export const LOAN_STATUS: Record<string, string> = {
  open: 'Being repaid',
  overdue: 'Overdue',
  repaid: 'Repaid',
  cancelled: 'Cancelled',
};

const AMOUNT = /^\d+(\.\d{1,2})?$/;
const cents = (v: string) => Math.round(Number(v || 0) * 100);

/** What is wrong with a repayment as typed, or '' when it can be sent. */
export function repaymentProblem(principal: string, interest: string, outstanding: string): string {
  const parts = [principal.trim(), interest.trim()];
  if (parts.some((p) => p !== '' && !AMOUNT.test(p))) return 'Amounts are numbers, like 5000.';
  if (cents(parts[0]!) + cents(parts[1]!) <= 0) return 'Give what was paid.';
  if (cents(parts[0]!) > cents(outstanding)) return 'That is more of the loan than is still owed.';
  return '';
}

/** Principal still owed on loans being repaid, and how much of it is overdue. */
export function loanTotals(loans: Loan[]) {
  const sum = (list: Loan[]) => list.reduce((n, l) => n + cents(l.outstanding), 0) / 100;
  const running = loans.filter((l) => l.status === 'open' || l.status === 'overdue');
  return { owed: sum(running), overdue: sum(running.filter((l) => l.status === 'overdue')) };
}
