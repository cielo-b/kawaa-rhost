import { describe, expect, it } from 'vitest';

import {
  byAttention,
  filterPositions,
  floatOverspent,
  hasSomethingToSettle,
  holdsFloat,
  settledSummary,
  settlementActions,
  settlementTone,
  stationBalance,
  stationLineText,
  totals,
} from './agent-money';
import type { AgentMoney, AgentSettlement } from './models';

function money(partial: Partial<AgentMoney>): AgentMoney {
  return {
    agent_id: 'a1',
    agent_code: 'A0001',
    full_name: 'Agent One',
    session_id: 's1',
    currency: 'RWF',
    commission_per_kg: '20.00',
    sites: [],
    float_issued: '0.00',
    float_returned: '0.00',
    float_spent: '0.00',
    float_in_hand: '0.00',
    own_money_spent: '0.00',
    commission_earned: '0.00',
    commission_kg: '0.000',
    owed_unclaimed: '0.00',
    awaiting_payment: '0.00',
    paid: '0.00',
    deliveries: 0,
    station_kg: '0.000',
    station_loads: 0,
    on_the_way_kg: '0.000',
    station_unpriced_kg: '0.000',
    station_lines: [],
    station_value: null,
    float_unexplained: null,
    ...partial,
  };
}

describe('an agent’s cash position', () => {
  it('knows when there is something to pay back and something to account for', () => {
    const idle = money({});
    expect(hasSomethingToSettle(idle)).toBe(false);
    expect(holdsFloat(idle)).toBe(false);

    const busy = money({ float_in_hand: '180000.00', owed_unclaimed: '20800.00' });
    expect(hasSomethingToSettle(busy)).toBe(true);
    expect(holdsFloat(busy)).toBe(true);
    expect(floatOverspent(busy)).toBe(false);
  });

  it('flags a float that has been overspent, which means a handover was never recorded', () => {
    expect(floatOverspent(money({ float_in_hand: '-5000.00' }))).toBe(true);
  });

  it('says where the money the cooperative owes has got to', () => {
    expect(settledSummary(money({}))).toBe('Nothing claimed yet');
    expect(settledSummary(money({ awaiting_payment: '100.00' }))).toBe(
      'On a statement, waiting to be paid',
    );
    expect(settledSummary(money({ paid: '100.00' }))).toBe('Everything paid so far');
    expect(settledSummary(money({ awaiting_payment: '50.00', paid: '100.00' }))).toBe(
      'On a statement, and some already paid',
    );
  });

  it('puts whoever is owed money first, then whoever is holding cash', () => {
    const list = [
      money({ agent_id: 'quiet', full_name: 'Quiet' }),
      money({ agent_id: 'holding', full_name: 'Holding', float_in_hand: '50000.00' }),
      money({ agent_id: 'owed', full_name: 'Owed', owed_unclaimed: '1000.00' }),
    ];
    expect(byAttention(list).map((m) => m.agent_id)).toEqual(['owed', 'holding', 'quiet']);
  });

  it('adds up the three pots across agents', () => {
    const list = [
      money({
        float_in_hand: '100000.00',
        owed_unclaimed: '2000.00',
        commission_earned: '3000.00',
      }),
      money({ float_in_hand: '50000.50', owed_unclaimed: '1000.00', commission_earned: '500.00' }),
    ];
    expect(totals(list)).toEqual({ inHand: 15_000_050, owed: 300_000, commission: 350_000 });
  });
});

describe('what may be done to a statement', () => {
  const settlement = (status: AgentSettlement['status']): AgentSettlement => ({
    id: 'st1',
    agent_id: 'a1',
    agent_code: 'A0001',
    full_name: 'Agent One',
    session_id: 's1',
    currency: 'RWF',
    own_money_amount: '18000.00',
    commission_amount: '2800.00',
    total_amount: '20800.00',
    status,
    note: null,
    approvers: [],
    created_at: '2026-03-15T10:00:00Z',
    decided_at: null,
    decision_reason: null,
    paid_at: null,
    payout_method: null,
    payout_reference: null,
    items: [],
  });
  const approver = { id: 'u1', canApprove: true, canPay: false };
  const accountant = { id: 'u2', canApprove: false, canPay: true };

  it('needs a second pair of eyes', () => {
    const own = settlementActions(settlement('pending_approval'), approver, true);
    expect(own.canApprove).toBe(false);
    expect(own.reason).toContain('somebody else');
    // Refusing one's own is allowed: it only frees what it covered.
    expect(own.canReject).toBe(true);

    const other = settlementActions(settlement('pending_approval'), approver, false);
    expect([other.canApprove, other.canReject, other.canPay]).toEqual([true, true, false]);
  });

  it('pays only what has been approved', () => {
    expect(settlementActions(settlement('pending_approval'), accountant, false).canPay).toBe(false);
    expect(settlementActions(settlement('approved'), accountant, false).canPay).toBe(true);
    expect(settlementActions(settlement('paid'), accountant, false).canPay).toBe(false);
  });

  it('colours each status', () => {
    expect(settlementTone('paid')).toBe('ok');
    expect(settlementTone('pending_approval')).toBe('warn');
    expect(settlementTone('rejected')).toBe('danger');
    expect(settlementTone('approved')).toBe('info');
  });
});

describe('what the washing station’s weight accounts for', () => {
  it('shows each grade at its price, and why some kilos are not counted', () => {
    const line = {
      facility_id: 'f1',
      facility_name: 'Rwinyana',
      grade_id: 'g',
      grade_name: 'Gold',
      price_per_kg: '600.00',
      kg: '120.000',
      value: '72000.00',
    };
    expect(stationLineText(line, [line], 'RWF')).toBe('Gold: 120 kg × 600 = 72,000');
    const old = {
      ...line,
      grade_id: null,
      grade_name: null,
      price_per_kg: null,
      value: null,
      kg: '371.000',
    };
    expect(stationLineText(old, [line, old], 'RWF')).toBe(
      'No grade: 371 kg, weighed as a total only, not counted',
    );
    const noPrice = {
      ...line,
      facility_id: 'f2',
      facility_name: 'Nyange',
      price_per_kg: null,
      value: null,
    };
    expect(stationLineText(noPrice, [line, noPrice], 'RWF')).toBe(
      'Gold (Nyange): 120 kg, no price when sent, not counted',
    );
  });

  it('says what is left to explain, covered or over, and nothing without a value', () => {
    expect(stationBalance(money({}))).toEqual({ kind: 'unset' });
    expect(stationBalance(money({ float_unexplained: '120800.00' }))).toEqual({
      kind: 'left',
      cents: 12_080_000,
    });
    expect(stationBalance(money({ float_unexplained: '0.00' }))).toEqual({
      kind: 'covered',
      cents: 0,
    });
    expect(stationBalance(money({ float_unexplained: '-6000.00' }))).toEqual({
      kind: 'over',
      cents: 600_000,
    });
  });
});

describe('filterPositions', () => {
  const rows = [
    money({
      agent_id: '1',
      full_name: 'Alice Mukamana',
      agent_code: 'A1',
      owed_unclaimed: '500.00',
    }),
    money({ agent_id: '2', full_name: 'Bob', agent_code: 'B2', float_in_hand: '100.00' }),
    money({ agent_id: '3', full_name: 'Cy', agent_code: 'C3', float_in_hand: '-5.00' }),
  ];
  const ids = (text: string, show: 'all' | 'owed' | 'holding' | 'overspent') =>
    filterPositions(rows, { text, show }).map((m) => m.agent_id);
  it('matches name or code, ignoring case', () => {
    expect(ids('mukam', 'all')).toEqual(['1']);
    expect(ids('b2', 'all')).toEqual(['2']);
  });
  it('narrows by what needs doing', () => {
    expect(ids('', 'owed')).toEqual(['1']);
    expect(ids('', 'holding')).toEqual(['2']);
    expect(ids('', 'overspent')).toEqual(['3']);
  });
});
