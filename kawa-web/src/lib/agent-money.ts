/**
 * Reading an agent's cash position.
 *
 * Three pots, which the office must not confuse:
 *
 *   1. **Float** — the cooperative's own cash, handed to the agent to buy with.
 *      It is the cooperative's money until a farmer takes it, so what the agent
 *      holds has to be accounted for: `float_in_hand` is what should be in their
 *      pocket right now, and a cash count at the site checks it against reality.
 *   2. **Own money** — purchases the agent pre-financed. The cooperative owes
 *      this back.
 *   3. **Commission** — what the agent earns per kilo bought, accrued per
 *      delivery at the rate in force when it was recorded.
 *
 * 2 and 3 are paid together on a statement, so the money the cooperative owes
 * is one number (`owed_unclaimed`) and the screens never add them by hand.
 */
import type { AgentMoney, AgentSettlement, SettlementStatus } from './models';
import { formatPrice, parseAmount, parseSignedAmount } from './money';

/** Whether anything is outstanding, which is what makes a statement possible. */
export function hasSomethingToSettle(money: AgentMoney): boolean {
  return (parseAmount(money.owed_unclaimed) ?? 0) > 0;
}

/** Whether the agent is holding cooperative cash that has to come back. */
export function holdsFloat(money: AgentMoney): boolean {
  return (parseSignedAmount(money.float_in_hand) ?? 0) > 0;
}

/**
 * The float gone wrong: the records say the agent has spent more cooperative
 * cash than they were ever given. That is not an accounting rounding — it means
 * a float handover was never recorded, or a delivery was paid from a pocket
 * nobody declared — so the screen has to say so rather than show a negative.
 */
export function floatOverspent(money: AgentMoney): boolean {
  return (parseSignedAmount(money.float_in_hand) ?? 0) < 0;
}

/** What the office is waiting to pay, and what it has paid, as one summary line. */
export function settledSummary(money: AgentMoney): string {
  const awaiting = parseAmount(money.awaiting_payment) ?? 0;
  const paid = parseAmount(money.paid) ?? 0;
  if (awaiting > 0 && paid > 0) return 'On a statement, and some already paid';
  if (awaiting > 0) return 'On a statement, waiting to be paid';
  if (paid > 0) return 'Everything paid so far';
  return 'Nothing claimed yet';
}

/** How a statement's status should read on screen (a Tag/Banner kind). */
export function settlementTone(status: SettlementStatus): 'ok' | 'warn' | 'info' | 'danger' {
  switch (status) {
    case 'paid':
      return 'ok';
    case 'pending_approval':
      return 'warn';
    case 'rejected':
      return 'danger';
    default:
      return 'info';
  }
}

/** What may be done to a statement, given what the user holds. */
export interface SettlementActions {
  /** Approving one's own statement is refused by the API (four eyes). */
  canApprove: boolean;
  canReject: boolean;
  canPay: boolean;
  /** Why none of the above is offered, when that needs saying. */
  reason: string | null;
}

export function settlementActions(
  settlement: AgentSettlement,
  user: { id: string | null; canApprove: boolean; canPay: boolean },
  createdByMe: boolean,
): SettlementActions {
  const waiting = settlement.status === 'pending_approval';
  const approved = settlement.status === 'approved';
  const mine = createdByMe;
  return {
    canApprove: waiting && user.canApprove && !mine,
    canReject: waiting && user.canApprove,
    canPay: approved && user.canPay,
    reason:
      waiting && user.canApprove && mine
        ? 'You drew this up, so somebody else must approve it.'
        : null,
  };
}

/**
 * Agents sorted for the accountant: whoever needs attention first — money owed
 * to them, then cooperative cash they are holding, then the rest by name.
 */
export function byAttention(positions: AgentMoney[]): AgentMoney[] {
  const owed = (m: AgentMoney) => parseAmount(m.owed_unclaimed) ?? 0;
  const held = (m: AgentMoney) => parseSignedAmount(m.float_in_hand) ?? 0;
  return [...positions].sort(
    (a, b) => owed(b) - owed(a) || held(b) - held(a) || a.full_name.localeCompare(b.full_name),
  );
}

/** The totals across every agent, for the page's heading. */
export function totals(positions: AgentMoney[]): {
  inHand: number;
  owed: number;
  commission: number;
} {
  const sum = (pick: (m: AgentMoney) => string) =>
    positions.reduce((total, m) => total + (parseSignedAmount(pick(m)) ?? 0), 0);
  return {
    inHand: sum((m) => m.float_in_hand),
    owed: sum((m) => m.owed_unclaimed),
    commission: sum((m) => m.commission_earned),
  };
}

/**
 * How one part of the station's weight was valued: the grade's kilos at the
 * price the sending site paid when the load left. The site is named only when
 * the agent's loads came from more than one.
 */
export function stationLineText(
  line: AgentMoney['station_lines'][number],
  lines: AgentMoney['station_lines'],
  currency: string,
): string {
  const kg = `${Number(line.kg).toLocaleString('en-US')} kg`;
  const manySites = new Set(lines.map((l) => l.facility_id)).size > 1;
  const what = `${line.grade_name ?? 'No grade'}${manySites ? ` (${line.facility_name})` : ''}: ${kg}`;
  if (line.price_per_kg === null || line.value === null) {
    return `${what}, ${line.grade_name === null ? 'weighed as a total only' : 'no price when sent'}, not counted`;
  }
  return `${what} × ${formatPrice(line.price_per_kg, currency)} = ${formatPrice(line.value, currency)}`;
}

/**
 * What the washing station's weights leave of the cooperative money an agent
 * used: still to explain, covered with this much over, or nothing to say while
 * none of the weighed kilos has a price.
 */
export function stationBalance(
  money: AgentMoney,
): { kind: 'unset' } | { kind: 'left' | 'covered' | 'over'; cents: number } {
  const left = money.float_unexplained === null ? null : parseSignedAmount(money.float_unexplained);
  if (left === null) return { kind: 'unset' };
  if (left > 0) return { kind: 'left', cents: left };
  return left === 0 ? { kind: 'covered', cents: 0 } : { kind: 'over', cents: -left };
}

export type MoneyShow = 'all' | 'owed' | 'holding' | 'overspent';

export const MONEY_SHOW_OPTIONS: { value: MoneyShow; label: string }[] = [
  { value: 'all', label: 'All agents' },
  { value: 'owed', label: 'Owed money' },
  { value: 'holding', label: 'Holding cash' },
  { value: 'overspent', label: 'Spent more than given' },
];

/** Narrows the agents by name or code, and by what needs doing about their money. */
export function filterPositions(
  positions: AgentMoney[],
  filters: { text: string; show: MoneyShow },
): AgentMoney[] {
  const needle = filters.text.trim().toLowerCase();
  return positions.filter((m) => {
    if (
      needle &&
      !m.full_name.toLowerCase().includes(needle) &&
      !m.agent_code.toLowerCase().includes(needle)
    ) {
      return false;
    }
    switch (filters.show) {
      case 'owed':
        return hasSomethingToSettle(m);
      case 'holding':
        return holdsFloat(m);
      case 'overspent':
        return floatOverspent(m);
      default:
        return true;
    }
  });
}
