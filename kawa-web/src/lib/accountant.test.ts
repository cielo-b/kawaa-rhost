import { describe, expect, it } from 'vitest';

import { deskSummary } from './accountant';
import type { AgentMoney, AgentSettlement } from './models';

const money = (p: Partial<AgentMoney>) =>
  ({
    float_in_hand: '0.00',
    owed_unclaimed: '0.00',
    commission_earned: '0.00',
    ...p,
  }) as AgentMoney;
const statement = (p: Partial<AgentSettlement>) =>
  ({ total_amount: '0.00', ...p }) as AgentSettlement;

describe('deskSummary', () => {
  it('is all zero with nothing to do', () => {
    expect(deskSummary([], [])).toEqual({
      floatInHand: 0,
      owedUnclaimed: 0,
      agentsHoldingFloat: 0,
      agentsToSettle: 0,
      awaitingApproval: 0,
      awaitingPayment: { count: 0, cents: 0 },
    });
  });

  it('counts the agents who need chasing or settling', () => {
    const s = deskSummary(
      [
        money({ float_in_hand: '1000.00', owed_unclaimed: '0.00' }),
        money({ float_in_hand: '-50.00', owed_unclaimed: '250.50' }),
        money({}),
      ],
      [],
    );
    expect(s.floatInHand).toBe(95000);
    expect(s.owedUnclaimed).toBe(25050);
    expect(s.agentsHoldingFloat).toBe(1);
    expect(s.agentsToSettle).toBe(1);
  });

  it('separates statements waiting for approval from those waiting for payment', () => {
    const s = deskSummary(
      [],
      [
        statement({ status: 'pending_approval', total_amount: '10.00' }),
        statement({ status: 'approved', total_amount: '300.00' }),
        statement({ status: 'approved', total_amount: '200.25' }),
        statement({ status: 'paid', total_amount: '999.00' }),
        statement({ status: 'rejected', total_amount: '5.00' }),
      ],
    );
    expect(s.awaitingApproval).toBe(1);
    expect(s.awaitingPayment).toEqual({ count: 2, cents: 50025 });
  });
});
