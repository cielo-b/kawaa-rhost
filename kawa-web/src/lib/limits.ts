/**
 * How each limit reads on the Limits & approvals page: one plain sentence for where it stands now.
 *
 * The three limits are set on their own pages; this only describes them, so a Director can see
 * all three at once without opening each.
 */
import type { ApprovalRules, ExpenseSettings, StockTolerance, WeightTolerance } from './models';
import { formatPrice } from './money';
import { kgText } from './stock';

/** How far two weighings of the same coffee may differ before a manager is asked. */
export function weightSummary(limit: WeightTolerance): string {
  const parts = [
    `${Number(limit.percent).toLocaleString('en-US', { maximumFractionDigits: 2 })}% of the first weight`,
  ];
  if (limit.min_kg !== null) parts.push(`at least ${kgText(limit.min_kg)}`);
  if (limit.max_kg !== null) parts.push(`at most ${kgText(limit.max_kg)}`);
  return `Two weighings may differ by ${parts.join(', ')}.`;
}

/** How far a count may differ from the books before somebody else must approve it. */
export function stockSummary(limit: StockTolerance): string {
  return `A count may differ from the books by up to ${kgText(limit.free_kg)} without approval.`;
}

/** When an expense needs somebody else's approval. */
export function expenseSummary(settings: ExpenseSettings): string {
  if (settings.approval_limit === null)
    return 'Every expense and every cash payment needs approval.';
  return `Up to ${formatPrice(settings.approval_limit, settings.currency)} ${settings.currency} is approved when recorded; more needs approval.`;
}

/** Whether any payment needs more than one approver, or only some people to approve it. */
export function approvalSummary(rules: ApprovalRules): string {
  const set = rules.items.length;
  if (set === 0) return 'No rules: one approver who may approve is enough for every payment.';
  const kinds = new Set(rules.items.map((b) => b.kind)).size;
  return `${set === 1 ? '1 rule' : `${set} rules`} set for ${kinds === 1 ? '1 kind' : `${kinds} kinds`} of payment.`;
}
