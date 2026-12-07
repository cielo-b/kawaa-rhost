import { describe, expect, it } from 'vitest';

import type { Delivery } from './models';
import { kgBySite, kgByWeek, seasonStats, topFarmers } from './season-stats';

const d = (over: Partial<Delivery>): Delivery => ({
  status: 'verified',
  farmer_id: 'f1',
  farmer_name: 'Ann',
  facility_id: 's1',
  total_net_kg: '10',
  total_amount: '5000',
  device_recorded_at: '2026-11-04T08:00:00',
  ...over,
});

describe('seasonStats', () => {
  it('counts farmers once and skips cancelled deliveries', () => {
    const s = seasonStats([d({}), d({}), d({ farmer_id: 'f2' }), d({ status: 'voided' })]);
    expect(s).toMatchObject({ deliveries: 3, farmers: 2, kg: 30, cents: 1500000 });
  });
  it('flags deliveries needing review', () => {
    expect(
      seasonStats([
        d({ status: 'late_pending' }),
        d({ status: 'recorded', review_reasons: ['weight_variance'] }),
        d({}),
      ]).needsReview,
    ).toBe(2);
  });
});

describe('groupings', () => {
  it('sums by site and ranks farmers', () => {
    const list = [d({}), d({ facility_id: 's2', farmer_name: 'Bo', total_net_kg: '30' })];
    expect(kgBySite(list, { s1: 'North', s2: 'South' })).toEqual([
      { label: 'South', value: 30 },
      { label: 'North', value: 10 },
    ]);
    expect(topFarmers(list)[0]).toEqual({ label: 'Bo', value: 30 });
  });
  it('groups by the Monday of the week', () => {
    // 2026-11-04 is a Wednesday; its week starts on Monday 11-02.
    expect(kgByWeek([d({}), d({ device_recorded_at: '2026-11-06T08:00:00' })])).toEqual([
      { label: '11-02', value: 20 },
    ]);
  });
});

describe('kgBySeason', () => {
  it('sums per season', async () => {
    const { kgBySeason } = await import('./season-stats');
    const list = [d({ session_id: 'a' }), d({ session_id: 'a' }), d({ session_id: 'b' })];
    expect(kgBySeason(list, { a: '2026 main', b: '2025 main' })).toEqual([
      { label: '2026 main', value: 20 },
      { label: '2025 main', value: 10 },
    ]);
  });
});
