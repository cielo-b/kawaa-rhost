import { describe, expect, it } from 'vitest';

import type { StockOutRequest, StockCarrier, StockMovement } from './models';
import {
  carrierLabel,
  carrierText,
  filterMovements,
  gradeText,
  kgText,
  pendingRequests,
  saleCents,
  signedKgText,
  sharePercent,
  stageTotals,
  stockLineText,
} from './stock';

const move = (extra: Partial<StockMovement>) =>
  ({
    kind: 'in',
    source: 'load',
    grade_name: 'Gold',
    counterparty: 'Kinigi',
    reference: 'KIN-D001',
    by: null,
    note: null,
    ...extra,
  }) as StockMovement;

describe('stock', () => {
  it('shows kilos plainly, and differences with a sign', () => {
    expect(kgText('99.500')).toBe('99.5 kg');
    expect(kgText('1250.000')).toBe('1,250 kg');
    expect(signedKgText('0.500')).toBe('+0.5 kg');
    expect(signedKgText('-40.000')).toBe('−40 kg');
    expect(signedKgText('0.000')).toBe('0 kg');
  });
  it('says what a line is of', () => {
    expect(gradeText('Gold', 'Cherry')).toBe('Gold · Cherry');
    expect(gradeText(null, 'Cherry')).toBe('Cherry (no grade)');
  });
  it('filters movements by kind and by what was typed', () => {
    const list = [
      move({}),
      move({
        kind: 'out',
        source: 'send_out',
        grade_name: 'Frota',
        counterparty: 'Dry Mill One',
        reference: 'OUT-001',
      }),
      move({
        kind: 'adjust',
        source: 'count',
        grade_name: null,
        counterparty: null,
        reference: null,
        by: 'Alice',
      }),
    ];
    expect(filterMovements(list, { search: '', kind: 'out' })).toHaveLength(1);
    expect(filterMovements(list, { search: 'mill', kind: 'all' })).toHaveLength(1);
    expect(filterMovements(list, { search: 'ALICE', kind: 'all' })).toHaveLength(1);
    expect(filterMovements(list, { search: 'gold', kind: 'in' })).toHaveLength(1);
    expect(filterMovements(list, { search: '  ', kind: 'all' })).toHaveLength(3);
    const carried = [
      move({
        kind: 'out',
        source: 'send_out',
        carrier_name: 'Truck Eric',
        carrier_plate: 'RAD123B',
      }),
      move({}),
    ];
    expect(filterMovements(carried, { search: 'rad123', kind: 'all' })).toHaveLength(1);
    expect(filterMovements(carried, { search: 'ERIC', kind: 'all' })).toHaveLength(1);
  });
});

describe('bagging and selling', () => {
  it('works out what a sale came to', () => {
    expect(saleCents('60', '3500')).toBe(21000000);
    expect(saleCents('62.5', '3500.50')).toBe(21878125);
    expect(saleCents('', '3500')).toBeNull();
    expect(saleCents('10', '0')).toBeNull();
  });
});

describe('who carried it', () => {
  it('says who carried the coffee, or a dash when nobody was recorded', () => {
    expect(carrierText({ carrier_name: 'Truck Eric', carrier_plate: 'RAD123B' })).toBe(
      'Truck Eric · RAD123B',
    );
    expect(carrierText({ carrier_name: "Buyer's driver", carrier_plate: null })).toBe(
      "Buyer's driver",
    );
    expect(carrierText({ carrier_name: null, carrier_plate: null })).toBe('—');
  });
  it('labels a carrier in the list with their plate and whether they were used before', () => {
    const c = (extra: Partial<StockCarrier>) =>
      ({
        transporter_id: null,
        name: 'Eric',
        phone: null,
        plate: null,
        source: 'registered',
        ...extra,
      }) as StockCarrier;
    expect(carrierLabel(c({}))).toBe('Eric');
    expect(carrierLabel(c({ plate: 'RAD123B' }))).toBe('Eric (RAD123B)');
    expect(carrierLabel(c({ source: 'recent', plate: 'RAB999C' }))).toBe(
      'Eric (RAB999C, used before)',
    );
  });
});

describe('what a line of stock is', () => {
  it('names the grade and the coffee type', () => {
    expect(stockLineText({ grade_name: 'A1', coffee_form: 'dry_parchment' }, 'Dry parchment')).toBe(
      'A1 · Dry parchment',
    );
    expect(stockLineText({ grade_name: null, coffee_form: 'green' }, 'Green')).toBe(
      'No grade · Green',
    );
  });
});

describe('send-outs waiting for approval', () => {
  it('counts the waiting ones', () => {
    const r = (status: StockOutRequest['status']) => ({ status }) as StockOutRequest;
    expect(pendingRequests([r('pending'), r('approved'), r('pending'), r('rejected')])).toBe(2);
    expect(pendingRequests([])).toBe(0);
  });
});

describe('where the coffee is', () => {
  const l = (
    coffee_form: 'cherry' | 'dry_parchment' | 'green',
    kg: string,
    sacks: number | null,
  ) => ({ coffee_form, kg, sacks });
  it('adds the stock up by stage, and says when the sacks of dried coffee are not all known', () => {
    const t = stageTotals([
      l('cherry', '600.000', null),
      l('dry_parchment', '120.500', 2),
      l('dry_parchment', '60.000', null),
      l('green', '5.000', null),
    ]);
    expect(t).toMatchObject({
      cherryKg: 600,
      driedKg: 180.5,
      driedSacks: 2,
      driedSacksKnown: false,
      otherKg: 5,
      totalKg: 785.5,
    });
    expect(stageTotals([l('dry_parchment', '10.000', 1)])).toMatchObject({
      driedSacksKnown: true,
      driedSacks: 1,
    });
    expect(stageTotals([])).toMatchObject({ totalKg: 0, driedSacksKnown: true });
  });
  it('turns a share into a whole percentage, and zero when there is nothing', () => {
    expect(sharePercent(1, 3)).toBe(33);
    expect(sharePercent(2, 3)).toBe(67);
    expect(sharePercent(5, 0)).toBe(0);
    expect(sharePercent(-1, 10)).toBe(0);
  });
});

describe('mergeOnHand', () => {
  const line = (kg: string, sacks: number | null) => ({
    grade_id: 'g1',
    grade_name: 'A',
    coffee_form: 'dry_parchment' as const,
    kg,
    sacks,
    in_kg: kg,
    out_kg: '0.000',
    used_kg: '0.000',
    adjusted_kg: '0.000',
    reserved_kg: '0.000',
    reserved_sacks: 0,
  });

  it('adds the same grade and form across stations', async () => {
    const { mergeOnHand } = await import('./stock');
    const m = mergeOnHand([
      { lines: [line('10.000', 1)], total_kg: '10.000' },
      { lines: [line('5.500', null)], total_kg: '5.500' },
    ]);
    expect(m.total_kg).toBe('15.500');
    expect(m.lines).toHaveLength(1);
    expect(m.lines[0]?.kg).toBe('15.500');
    expect(m.lines[0]?.sacks).toBe(1);
  });
});
