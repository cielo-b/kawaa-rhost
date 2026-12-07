import { describe, expect, it } from 'vitest';

import type { OversightTraceability } from './models';
import { flowSteps } from './traceability';

const flow: OversightTraceability['flow'] = {
  bought_at_sites_kg: '100.000',
  bought_at_stations_kg: '0.000',
  sent_kg: '130.000',
  received_kg: '128.000',
  lost_kg: '2.000',
  in_transit_kg: '0.000',
  not_on_a_load_kg: '-30.000',
  no_slip_loads: 1,
  no_slip_kg: '5.000',
  cherry_processed_kg: '0.000',
  parchment_from_known_cherry_kg: '0.000',
  parchment_without_cherry_kg: '0.000',
  to_dry_mill_kg: '0.000',
  parchment_sold_kg: '0.000',
  parchment_sent_elsewhere_kg: '0.000',
  parchment_in_stock_kg: '0.000',
  added_by_hand_kg: '0.000',
  dry_mill_received_kg: '0.000',
  dry_mill_short_kg: '0.000',
  milled_parchment_kg: '0.000',
  green_made_kg: '0.000',
  green_sold_kg: '0.000',
  green_sent_kg: '0.000',
};

describe('flowSteps', () => {
  it('says when more was sent than bought, as a positive weight', () => {
    expect(flowSteps(flow).cherry).toContainEqual({
      label: 'Sent beyond what was bought at sites',
      kg: '30',
    });
  });

  it('counts the loads that came without a slip', () => {
    expect(flowSteps(flow).cherry).toContainEqual({
      label: 'Arrived without a slip',
      kg: '5.000',
      note: '1 load',
    });
  });
});
