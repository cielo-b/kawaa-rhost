import { describe, expect, it } from 'vitest';

import type { Dispatch, Trip } from './models';
import { kgByRoute, loadKgByWeek, loadStats, tripStats } from './transporter-stats';

const d = (over: Partial<Dispatch>): Dispatch =>
  ({
    status: 'received',
    dispatched_kg: '100',
    received_kg: '98',
    from_facility_name: 'North',
    to_facility_name: 'Station',
    dispatched_at: '2026-11-04T08:00:00',
    ...over,
  }) as Dispatch;

describe('loadStats', () => {
  it('measures arrival only over loads that were weighed', () => {
    const s = loadStats([d({}), d({ status: 'in_transit', received_kg: null })]);
    expect(s).toMatchObject({
      loads: 2,
      sentKg: 200,
      receivedKg: 98,
      inTransit: 1,
      arrivedPercent: 98,
    });
  });
  it('flags loads that lost too much', () => {
    expect(loadStats([d({ variance_status: 'transporter_liable' }), d({})]).flagged).toBe(1);
  });
  it('has no arrival figure before anything is weighed', () => {
    expect(loadStats([d({ status: 'in_transit', received_kg: null })]).arrivedPercent).toBeNull();
  });
});

describe('groupings', () => {
  it('groups kilos by the Monday of the week', () => {
    expect(loadKgByWeek([d({}), d({ dispatched_at: '2026-11-06T08:00:00' })])).toEqual([
      { label: '11-02', value: 200 },
    ]);
  });
  it('sums by route', () => {
    expect(kgByRoute([d({}), d({})])).toEqual([{ label: 'North → Station', value: 200 }]);
  });
});

describe('tripStats', () => {
  it('ignores cancelled pickups and counts farmers once', () => {
    const t = {
      status: 'handed_over',
      pickups: [
        { farmer_id: 'a', pickup_weight_kg: '10', status: 'delivered' },
        { farmer_id: 'a', pickup_weight_kg: '5', status: 'delivered' },
        { farmer_id: 'b', pickup_weight_kg: '99', status: 'cancelled' },
      ],
    } as Trip;
    expect(tripStats([t])).toEqual({ trips: 1, handedOver: 1, farmersServed: 1, kg: 15 });
  });
});
