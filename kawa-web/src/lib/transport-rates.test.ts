import { describe, expect, it } from 'vitest';

import type { TransportRate } from './models';
import {
  describeRate,
  groupRates,
  inForce,
  ratePayer,
  rateAmount,
  rateScope,
  sitesWithoutRate,
  washingStations,
} from './transport-rates';

function rate(over: Partial<TransportRate> = {}): TransportRate {
  return {
    id: `r-${Math.random().toString(36).slice(2)}`,
    session_id: 'season-1',
    facility_id: 's1',
    facility_code: 'S1',
    zone: null,
    vehicle_type: null,
    coffee_form: 'cherry',
    version: 1,
    currency: 'RWF',
    model: 'per_kg',
    rate: '15.00',
    minimum_per_trip: null,
    payer: 'cooperative',
    farmer_share_percent: null,
    effective_from: '2026-03-01T06:00:00Z',
    status: 'approved',
    notes: null,
    created_by: 'user-1',
    created_at: '2026-03-01T05:00:00Z',
    decided_by: 'user-2',
    decided_at: '2026-03-01T05:30:00Z',
    decision_reason: null,
    leg: 'farm_to_site',
    destination_facility_id: null,
    ...over,
  };
}

describe('rateAmount', () => {
  it('names the unit the model charges by, since a bare figure is ambiguous', () => {
    expect(rateAmount(rate({ model: 'per_kg' }))).toBe('15 RWF/kg');
    expect(rateAmount(rate({ model: 'per_sack' }))).toBe('15 RWF/sack');
    expect(rateAmount(rate({ model: 'per_trip', rate: '500.00' }))).toBe('500 RWF/trip');
  });

  it('shows the floor for a per-kilo rate that has one', () => {
    // The point of the model: a short, light trip is still worth making. The
    // currency is named once, in the rate itself, rather than twice in a line.
    expect(
      rateAmount(rate({ model: 'per_kg_with_min', rate: '15.00', minimum_per_trip: '500.00' })),
    ).toBe('15 RWF/kg, at least 500 a trip');
  });

  it('does not invent a floor the rate does not carry', () => {
    expect(rateAmount(rate({ model: 'per_kg_with_min', minimum_per_trip: null }))).toBe(
      '15 RWF/kg',
    );
  });
});

describe('ratePayer', () => {
  it('says who pays', () => {
    expect(ratePayer(rate({ payer: 'cooperative' }))).toBe('The cooperative');
    expect(ratePayer(rate({ payer: 'farmer' }))).toBe('The farmer');
  });

  it('spells out a split, because the stored share is the farmer’s half', () => {
    expect(ratePayer(rate({ payer: 'split', farmer_share_percent: '25.00' }))).toBe(
      'Farmer pays 25.00%, cooperative the rest',
    );
  });

  it('falls back to the plain label when a split carries no share', () => {
    expect(ratePayer(rate({ payer: 'split', farmer_share_percent: null }))).toBe(
      'Split between them',
    );
  });
});

describe('rateScope', () => {
  it('says a bare rate covers the whole site and any vehicle', () => {
    expect(rateScope(rate())).toBe('Whole site, any vehicle');
  });

  it('names the zone and vehicle a narrower rate is limited to', () => {
    expect(rateScope(rate({ zone: 'Nyarusiza', vehicle_type: 'bicycle' }))).toBe(
      'Zone Nyarusiza, by bicycle',
    );
  });
});

describe('describeRate', () => {
  it('reads as one line, for a cell or a confirmation', () => {
    expect(describeRate(rate())).toBe('15 RWF/kg — per kilo, the cooperative');
  });
});

describe('groupRates', () => {
  it('collects versions of one rate together, newest first', () => {
    const group = groupRates([rate({ version: 1 }), rate({ version: 3 }), rate({ version: 2 })]);
    expect(group).toHaveLength(1);
    expect(group[0]!.versions.map((v) => v.version)).toEqual([3, 2, 1]);
  });

  it('keeps rates with different scopes apart: they are not versions of each other', () => {
    const group = groupRates([
      rate(),
      rate({ zone: 'Nyarusiza' }),
      rate({ vehicle_type: 'bicycle' }),
      rate({ coffee_form: 'wet_parchment' }),
      rate({ leg: 'site_to_station', destination_facility_id: 'ws1' }),
    ]);
    expect(group).toHaveLength(5);
  });

  it('orders the whole-site rate before its exceptions, as a lookup resolves', () => {
    // The API takes the most specific match, so a reader should meet the
    // general case first and the narrowings after it.
    const group = groupRates([
      rate({ zone: 'Nyarusiza', vehicle_type: 'bicycle' }),
      rate({ zone: 'Nyarusiza' }),
      rate(),
    ]);
    expect(group.map((g) => [g.zone, g.vehicleType])).toEqual([
      [null, null],
      ['Nyarusiza', null],
      ['Nyarusiza', 'bicycle'],
    ]);
  });

  it('does not mutate what it was given', () => {
    const input = [rate({ version: 1 }), rate({ version: 2 })];
    const order = input.map((r) => r.version);
    groupRates(input);
    expect(input.map((r) => r.version)).toEqual(order);
  });
});

describe('inForce', () => {
  it('is the approved version, not simply the newest', () => {
    // A newer proposal sits behind the rate the field is actually paying by.
    const group = groupRates([
      rate({ version: 2, status: 'pending_approval', rate: '20.00' }),
      rate({ version: 1, status: 'approved', rate: '15.00' }),
    ])[0]!;
    expect(group.versions[0]!.version).toBe(2);
    expect(inForce(group)?.rate).toBe('15.00');
  });

  it('is null while nothing has been approved', () => {
    const group = groupRates([rate({ status: 'pending_approval' })])[0]!;
    expect(inForce(group)).toBeNull();
  });

  it('ignores a rejected or withdrawn version', () => {
    const group = groupRates([
      rate({ version: 2, status: 'rejected' }),
      rate({ version: 1, status: 'withdrawn' }),
    ])[0]!;
    expect(inForce(group)).toBeNull();
  });
});

describe('sitesWithoutRate', () => {
  const site = (id: string, status = 'open') => ({
    facility_id: id,
    facility_name: `Site ${id}`,
    site_status: status,
  });

  it('names an open site with no approved cherry rate', () => {
    const gaps = sitesWithoutRate(
      [site('s1'), site('s2')],
      [rate({ facility_id: 's1' })],
      'cherry',
    );
    expect(gaps.map((g) => g.facilityId)).toEqual(['s2']);
  });

  it('does not count a pending rate as cover', () => {
    const gaps = sitesWithoutRate(
      [site('s1')],
      [rate({ facility_id: 's1', status: 'pending_approval' })],
      'cherry',
    );
    expect(gaps).toHaveLength(1);
  });

  it('ignores a site that is not buying', () => {
    expect(sitesWithoutRate([site('s1', 'closed'), site('s2', 'pending')], [], 'cherry')).toEqual(
      [],
    );
  });

  it('does not let the onward leg cover the farm-to-site one', () => {
    // A rate for carrying the load to a washing station says nothing about
    // paying for a farmer's coffee coming in.
    const gaps = sitesWithoutRate(
      [site('s1')],
      [rate({ facility_id: 's1', leg: 'site_to_station', destination_facility_id: 'ws1' })],
      'cherry',
    );
    expect(gaps).toHaveLength(1);
  });

  it('matches on the coffee form asked about', () => {
    const rates = [rate({ facility_id: 's1', coffee_form: 'wet_parchment' })];
    expect(sitesWithoutRate([site('s1')], rates, 'cherry')).toHaveLength(1);
    expect(sitesWithoutRate([site('s1')], rates, 'wet_parchment')).toEqual([]);
  });
});

describe('washingStations', () => {
  const facility = (id: string, type: string, status = 'active') => ({ id, type, status });

  it('keeps only active washing stations', () => {
    // The destination of a site-to-station rate is never a collection site —
    // those are where the load comes *from* — and the API refuses anything
    // else, so offering one would guarantee a rejected submission.
    const all = [
      facility('cs', 'collection_site'),
      facility('ws', 'washing_station'),
      facility('mill', 'dry_mill'),
      facility('old', 'washing_station', 'inactive'),
    ];
    expect(washingStations(all).map((f) => f.id)).toEqual(['ws']);
  });

  it('is empty where an organization has no station yet', () => {
    expect(washingStations([facility('cs', 'collection_site')])).toEqual([]);
    expect(washingStations([])).toEqual([]);
  });
});
