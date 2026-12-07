import { describe, expect, it } from 'vitest';

import { farmerStats, kgByGrade, kgByMonth } from './farmer-stats';
import type { Delivery } from './models';

const d = (over: Partial<Delivery>): Delivery => ({
  status: 'verified',
  total_net_kg: '10',
  total_amount: '5000',
  device_recorded_at: '2026-11-10T08:00:00Z',
  lines: [{ grade_code: 'A', net_kg: '10' }],
  ...over,
});

describe('farmerStats', () => {
  it('ignores reversed and voided deliveries', () => {
    const s = farmerStats([d({}), d({ status: 'reversed' }), d({ status: 'voided' })]);
    expect(s).toMatchObject({ deliveries: 1, kg: 10, cents: 500000, avgPerKgCents: 50000 });
  });
  it('has no average before anything is weighed', () => {
    expect(farmerStats([]).avgPerKgCents).toBeNull();
  });
});

describe('kgByMonth', () => {
  it('fills empty months with zero', () => {
    const rows = kgByMonth([d({})], 3, new Date(2026, 10, 20));
    expect(rows.map((r) => r.value)).toEqual([0, 0, 10]);
  });
});

describe('kgByGrade', () => {
  it('adds kilos per grade', () => {
    expect(kgByGrade([d({}), d({})])).toEqual([{ label: 'A', value: 20 }]);
  });
});
