import { describe, expect, it } from 'vitest';

import { NO_LOT_FILTERS, filterLots, lotActions, totalOwed } from './milling';
import type { MillingLot } from './models';

const lot = (status: string, balance: string) => ({ status, balance }) as MillingLot;
const as =
  (...codes: string[]) =>
  (code: string) =>
    codes.includes(code);

describe('lotActions', () => {
  it('screens before anything is owed', () => {
    expect(
      lotActions(lot('received', '500.00'), as('drymill.record', 'stock.payment.record')),
    ).toEqual({ screen: true, pay: false, release: null, cancel: false });
  });

  it('releases a paid lot by the storekeeper, an unpaid one only on credit', () => {
    expect(lotActions(lot('screened', '0.00'), as('drymill.record')).release).toBe('paid');
    expect(lotActions(lot('screened', '10.00'), as('drymill.record')).release).toBeNull();
    expect(lotActions(lot('screened', '10.00'), as('stock.out.approve')).release).toBe('credit');
  });

  it('still takes money after a lot left on credit', () => {
    expect(lotActions(lot('released', '10.00'), as('stock.payment.record')).pay).toBe(true);
  });
});

describe('totalOwed', () => {
  it('counts only what has been screened', () => {
    expect(
      totalOwed([lot('received', '100'), lot('screened', '0.10'), lot('released', '0.20')]),
    ).toBe(0.3);
  });
});

describe('filterLots', () => {
  const lot = (patch: Partial<MillingLot>) =>
    ({
      number: 'LOT-00001',
      client_name: 'Dukunde',
      client_contact: null,
      client_work_address: 'Huye',
      status: 'screened',
      balance: '10.00',
      received_at: '2026-11-10T12:00:00Z',
      ...patch,
    }) as MillingLot;
  const lots = [
    lot({}),
    lot({
      number: 'LOT-00002',
      client_name: 'Abahuje',
      status: 'received',
      client_work_address: null,
    }),
    lot({
      number: 'LOT-00003',
      status: 'released',
      balance: '0.00',
      received_at: '2026-12-01T12:00:00Z',
    }),
  ];
  const found = (patch: Partial<typeof NO_LOT_FILTERS>) =>
    filterLots(lots, { ...NO_LOT_FILTERS, ...patch }).map((l) => l.number.slice(-1));

  it('keeps everything when nothing is asked', () => {
    expect(found({})).toEqual(['1', '2', '3']);
  });

  it('searches the client, number and address', () => {
    expect(found({ search: 'huye duk' })).toEqual(['1', '3']);
    expect(found({ search: '00002' })).toEqual(['2']);
  });

  it('narrows by status, money and day received', () => {
    expect(found({ status: 'received' })).toEqual(['2']);
    expect(found({ payment: 'owing' })).toEqual(['1']);
    expect(found({ payment: 'paid' })).toEqual(['3']);
    expect(found({ from: '2026-12-01' })).toEqual(['3']);
    expect(found({ to: '2026-11-10' })).toEqual(['1', '2']);
  });
});
