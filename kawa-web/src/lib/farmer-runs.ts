/**
 * Reading a farmer payment run: how it should look, and what the signed-in user may do with it.
 *
 * The API decides every rule; this keeps the screen from offering what it would refuse. A second
 * payment is approved with a different permission from an owed run, which is why both are asked.
 */
import { sayOn } from './approvals';
import type { FarmerPaymentRun, FarmerRunStatus } from './models';

export type RunTone = 'ok' | 'warn' | 'danger' | 'info';

export function runTone(status: FarmerRunStatus): RunTone {
  switch (status) {
    case 'paid':
      return 'ok';
    case 'pending_approval':
    case 'approved':
      return 'warn';
    case 'rejected':
      return 'danger';
    default:
      return 'info';
  }
}

export interface RunUser {
  id: string | null;
  canCreate: boolean;
  canApproveOwed: boolean;
  canApproveSecond: boolean;
  canPay: boolean;
}

export interface RunActions {
  approve: boolean;
  /** Reject it: as for approving, but also open to somebody who has already approved. */
  reject: boolean;
  pay: boolean;
  cancel: boolean;
  /** Why approving is not offered although the user may approve this kind, when that needs saying. */
  reason: string | null;
}

export function runActions(run: FarmerPaymentRun, user: RunUser): RunActions {
  const mayApprove = run.kind === 'second' ? user.canApproveSecond : user.canApproveOwed;
  const live = run.status === 'pending_approval' || run.status === 'approved';
  const own = user.id !== null && run.created_by_id === user.id;
  const say = sayOn(run.approval ?? null, user.id);
  const mayDecide = run.status === 'pending_approval' && mayApprove && !own;
  return {
    approve: mayDecide && say.approve,
    reject: mayDecide && say.reject,
    pay: run.status === 'approved' && user.canPay,
    cancel: live && (user.canCreate || mayApprove),
    reason:
      run.status === 'pending_approval' && mayApprove && own
        ? 'You drew this run up, so somebody else has to approve it.'
        : mayDecide
          ? say.why
          : null,
  };
}

/** The rates a person typed, as the API wants them: only grades with a rate, as `{grade_id, rate_per_kg}`. */
export function ratesFrom(
  typed: Record<string, string>,
): { grade_id: string; rate_per_kg: string }[] {
  return Object.entries(typed)
    .map(([grade_id, rate]) => ({ grade_id, rate_per_kg: rate.trim() }))
    .filter((r) => r.rate_per_kg !== '');
}

/** What is wrong with the typed rates, or null when they are fine. */
export function ratesProblem(typed: Record<string, string>): string | null {
  const given = ratesFrom(typed);
  if (given.length === 0) return 'Give a rate per kg for at least one grade.';
  if (
    given.some((r) => !/^\d{1,10}(\.\d{1,2})?$/.test(r.rate_per_kg) || Number(r.rate_per_kg) <= 0)
  ) {
    return 'Each rate must be an amount more than zero, such as 50.';
  }
  return null;
}
