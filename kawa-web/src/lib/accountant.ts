/**
 * The accountant's desk: what needs doing today, worked out from the records
 * the API already serves (agent cash positions and statements).
 *
 * Amounts are decimal strings from the API, so sums go through `parseSignedAmount`
 * and back through `formatAmount`, as the agent money screens do.
 */
import { totals } from './agent-money';
import type { AgentMoney, AgentSettlement } from './models';
import { parseAmount } from './money';

export interface DeskSummary {
  /** Cooperative cash agents hold right now. */
  floatInHand: number;
  /** Owed to agents and not yet put on a statement. */
  owedUnclaimed: number;
  /** Agents holding float, for the "chase it back" line. */
  agentsHoldingFloat: number;
  /** Agents with something owed that has no statement yet. */
  agentsToSettle: number;
  /** Statements drawn up and waiting for somebody to approve them. */
  awaitingApproval: number;
  /** Approved statements waiting to be paid out, and what they come to. */
  awaitingPayment: { count: number; cents: number };
}

export function deskSummary(positions: AgentMoney[], statements: AgentSettlement[]): DeskSummary {
  const sums = totals(positions);
  const approved = statements.filter((s) => s.status === 'approved');
  return {
    floatInHand: sums.inHand,
    owedUnclaimed: sums.owed,
    agentsHoldingFloat: positions.filter((m) => (parseAmount(m.float_in_hand) ?? 0) > 0).length,
    agentsToSettle: positions.filter((m) => (parseAmount(m.owed_unclaimed) ?? 0) > 0).length,
    awaitingApproval: statements.filter((s) => s.status === 'pending_approval').length,
    awaitingPayment: {
      count: approved.length,
      cents: approved.reduce((sum, s) => sum + (parseAmount(s.total_amount) ?? 0), 0),
    },
  };
}
