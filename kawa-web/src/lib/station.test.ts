import { describe, expect, it } from 'vitest';

import type { Dispatch } from './models';
import { inRange, lastDays } from './datetime';
import { filterLoads, onTheWay, sendingSites, stockByGrade, totalKg } from './station';

function load(p: Partial<Dispatch>): Dispatch {
  return { status: 'received', received_kg: '0', lines: [], ...p } as Dispatch;
}

const loads = [
  load({
    received_kg: '100',
    lines: [
      { grade_id: 'g1', grade_code: 'A', grade_name: 'A', received_kg: '60' },
      { grade_id: 'g2', grade_code: 'B', grade_name: 'B', received_kg: '30' },
    ],
  }),
  load({ received_kg: '50', lines: [] }),
  load({ status: 'in_transit', received_kg: null }),
];

describe('station', () => {
  it('adds only weighed loads', () => {
    expect(totalKg(loads)).toBe(150);
    expect(onTheWay(loads)).toHaveLength(1);
  });
  it('groups by grade and keeps unaccounted kilos apart', () => {
    expect(stockByGrade(loads)).toEqual([
      { name: 'A', kg: 60 },
      { name: 'B', kg: 30 },
      { name: null, kg: 60 },
    ]);
  });
});

describe('date range', () => {
  it('covers today for one day and counts back for more', () => {
    const today = new Date(2026, 10, 26, 15, 0);
    expect(lastDays(1, today)).toEqual({ from: '2026-11-26', to: '2026-11-26' });
    expect(lastDays(7, today)).toEqual({ from: '2026-11-20', to: '2026-11-26' });
    expect(lastDays(30, today).from).toBe('2026-10-28');
  });
  it('includes both ends and rejects other days', () => {
    const at = new Date(2026, 10, 20, 23, 30).toISOString();
    expect(inRange(at, '2026-11-20', '2026-11-26')).toBe(true);
    expect(inRange(at, '2026-11-21', '2026-11-26')).toBe(false);
    expect(inRange(at, '', '2026-11-19')).toBe(false);
    expect(inRange(null, '', '')).toBe(false);
  });
});

describe('filtering loads', () => {
  const sent = [
    load({
      slip_number: 'KIN-D001-T0001',
      from_facility_id: 's1',
      from_facility_name: 'Kinigi',
      transporter_name: 'Eric Truck',
    }),
    load({
      slip_number: 'MUS-D002-T0001',
      from_facility_id: 's2',
      from_facility_name: 'Musanze',
      transporter_name: 'Jean Moto',
    }),
    load({
      slip_number: 'KIN-D003-T0002',
      from_facility_id: 's1',
      from_facility_name: 'Kinigi',
      transporter_name: 'Jean Moto',
    }),
  ];
  it('lists each sending site once, by name', () => {
    expect(sendingSites(sent)).toEqual([
      { id: 's1', name: 'Kinigi' },
      { id: 's2', name: 'Musanze' },
    ]);
  });
  it('finds by slip, site or transporter, in any case', () => {
    expect(filterLoads(sent, { search: 'd002', fromId: '' })).toHaveLength(1);
    expect(filterLoads(sent, { search: 'KINIGI', fromId: '' })).toHaveLength(2);
    expect(filterLoads(sent, { search: 'jean', fromId: '' })).toHaveLength(2);
  });
  it('narrows to one site and combines with the search', () => {
    expect(filterLoads(sent, { search: '', fromId: 's2' })).toHaveLength(1);
    expect(filterLoads(sent, { search: 'jean', fromId: 's1' }).map((l) => l.slip_number)).toEqual([
      'KIN-D003-T0002',
    ]);
    expect(filterLoads(sent, { search: '  ', fromId: '' })).toHaveLength(3);
  });
});
