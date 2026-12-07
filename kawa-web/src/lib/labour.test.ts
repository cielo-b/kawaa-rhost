import { describe, expect, it } from 'vitest';

import {
  addDays,
  buildWeek,
  costPerKg,
  filterWeek,
  filterWorkers,
  formatMoney,
  mergeReports,
  owedTotal,
  weekDays,
  weekStart,
  paymentRanges,
  searchPayments,
  owedRows,
  workerStats,
} from './labour';
import type { LabourAttendanceRow, LabourOwed, LabourPayment, LabourWorker } from './models';

const owed = (amount: string) => ({ amount }) as LabourOwed;

describe('labour', () => {
  it('shows an amount in the local currency, without minor units', () => {
    expect(formatMoney('15000.00')).toBe('15,000 RWF');
  });
  it('adds what is owed', () => {
    expect(owedTotal([owed('1500.00'), owed('2000.50')])).toBe('3500.50');
    expect(owedTotal([])).toBe('0.00');
  });
  it('shows no cost per kilo until coffee was weighed', () => {
    expect(costPerKg(null)).toBe('—');
    expect(costPerKg('42.50')).toBe('43 RWF/kg');
  });
});

const worker = (full_name: string, extra: Partial<LabourWorker> = {}) =>
  ({
    id: full_name,
    full_name,
    task: null,
    phone: null,
    status: 'active',
    ...extra,
  }) as LabourWorker;

describe('filterWorkers', () => {
  const all = [
    worker('Paul Ake', { task: 'Sorting', phone: '0788111222' }),
    worker('James Mugabo', { task: 'Bagging', phone: '0788333444' }),
    worker('Alice Uwase', { task: 'sorting', status: 'inactive' }),
  ];
  it('finds by name, task or phone, in any case', () => {
    expect(filterWorkers(all, { search: 'PAUL', status: 'all' })).toHaveLength(1);
    expect(
      filterWorkers(all, { search: 'sorting', status: 'all' }).map((w) => w.full_name),
    ).toEqual(['Paul Ake', 'Alice Uwase']);
    expect(filterWorkers(all, { search: '333', status: 'all' }).map((w) => w.full_name)).toEqual([
      'James Mugabo',
    ]);
  });
  it('narrows by status, and combines it with the search', () => {
    expect(filterWorkers(all, { search: '', status: 'inactive' }).map((w) => w.full_name)).toEqual([
      'Alice Uwase',
    ]);
    expect(
      filterWorkers(all, { search: 'sorting', status: 'active' }).map((w) => w.full_name),
    ).toEqual(['Paul Ake']);
  });
  it('returns everyone for an empty search and all statuses', () => {
    expect(filterWorkers(all, { search: '  ', status: 'all' })).toHaveLength(3);
  });
});

describe('the week sheet', () => {
  const att = (
    worker_id: string,
    work_date: string,
    day_part: 'full' | 'half',
    amount: string,
    paid = false,
  ): LabourAttendanceRow => ({
    id: `${worker_id}${work_date}`,
    worker_id,
    work_date,
    day_part,
    task: null,
    rate: '1500.00',
    amount,
    payment_id: paid ? 'p1' : null,
  });
  const workers = [
    worker('paul', { full_name: 'Paul Ake', task: 'Sorting' }),
    worker('james', { full_name: 'James Mugabo', task: 'Bagging' }),
    worker('alice', { full_name: 'Alice Uwase', status: 'inactive' }),
  ];
  const rows = [
    att('paul', '2026-11-23', 'full', '1500.00', true), // Monday, paid
    att('paul', '2026-11-25', 'half', '750.00'), // Wednesday
    att('james', '2026-11-25', 'full', '2000.00'),
    att('james', '2026-11-30', 'full', '2000.00'), // next week: not here
  ];
  const sheet = buildWeek(workers, rows, '2026-11-23');

  it('finds the Monday of a week and lists Monday to Sunday', () => {
    expect(weekStart('2026-11-26')).toBe('2026-11-23');
    expect(weekStart('2026-11-29')).toBe('2026-11-23');
    expect(weekStart('2026-11-23')).toBe('2026-11-23');
    expect(weekDays('2026-11-23')[6]).toBe('2026-11-29');
    expect(addDays('2026-12-30', 3)).toBe('2027-01-02');
  });

  it('lays each person out Monday to Sunday with their totals', () => {
    const paul = sheet.rows.find((r) => r.worker.id === 'paul')!;
    expect(paul.cells.map((c) => c.part)).toEqual([
      'full',
      'none',
      'half',
      'none',
      'none',
      'none',
      'none',
    ]);
    expect(paul.cells[0]).toMatchObject({ paid: true, cents: 150000 });
    expect(paul.days).toBe(1.5);
    expect(paul.cents).toBe(225000);
    expect(paul.owedCents).toBe(75000); // only Wednesday is unpaid
    expect(sheet.perDay).toEqual([1, 0, 2, 0, 0, 0, 0]);
    expect(sheet.totalCents).toBe(425000);
    expect(sheet.rows.find((r) => r.worker.id === 'james')!.cents).toBe(200000); // not next Monday's
  });

  it('leaves out an inactive worker who did not work that week', () => {
    expect(sheet.rows.map((r) => r.worker.full_name)).toEqual(['James Mugabo', 'Paul Ake']);
    const worked = buildWeek(
      workers,
      [att('alice', '2026-11-24', 'full', '1800.00')],
      '2026-11-23',
    );
    expect(worked.rows.map((r) => r.worker.full_name)).toContain('Alice Uwase');
  });

  it('filters by name or task, or by who worked or is owed, and totals again', () => {
    const names = (s: typeof sheet) => s.rows.map((r) => r.worker.full_name);
    expect(names(filterWeek(sheet, { search: 'PAUL', show: 'all' }))).toEqual(['Paul Ake']);
    expect(names(filterWeek(sheet, { search: 'bagging', show: 'all' }))).toEqual(['James Mugabo']);
    expect(names(filterWeek(sheet, { search: '', show: 'owed' }))).toEqual([
      'James Mugabo',
      'Paul Ake',
    ]);
    const only = filterWeek(sheet, { search: 'james', show: 'all' });
    expect(only.perDay).toEqual([0, 0, 1, 0, 0, 0, 0]);
    expect(only.totalCents).toBe(200000);
    expect(sheet.totalCents).toBe(425000); // the whole week is untouched
  });
});

describe('mergeReports', () => {
  const report = (cost: string, kg: string, workers: number, closed: boolean) => ({
    facility_id: 'f',
    from: '2026-01-01',
    to: '2026-01-02',
    cost,
    paid: '0.00',
    owed: cost,
    received_kg: kg,
    cost_per_kg: null,
    days: [{ work_date: '2026-01-01', workers, cost, closed }],
    tasks: [{ task: 'Sorting', worker_days: workers, cost }],
  });

  it('adds costs and merges days and tasks', () => {
    const m = mergeReports([
      report('100.00', '50.000', 2, true),
      report('300.00', '150.000', 3, false),
    ]);
    expect(m.cost).toBe('400.00');
    expect(m.cost_per_kg).toBe('2.00');
    expect(m.days).toEqual([
      { work_date: '2026-01-01', workers: 5, cost: '400.00', closed: false },
    ]);
    expect(m.tasks).toEqual([{ task: 'Sorting', worker_days: 5, cost: '400.00' }]);
  });
});

describe('paymentRanges', () => {
  const ranges = (day: Date) => paymentRanges(day).map((r) => `${r.range.from} ${r.range.to}`);

  it('gives today, yesterday and the week since Monday', () => {
    expect(ranges(new Date(2026, 11, 2)).slice(0, 3)).toEqual([
      '2026-12-02 2026-12-02',
      '2026-12-01 2026-12-01',
      '2026-11-30 2026-12-02',
    ]);
  });

  it('counts today among the last 7, 15 and 30 days', () => {
    expect(ranges(new Date(2026, 11, 2)).slice(3)).toEqual([
      '2026-11-26 2026-12-02',
      '2026-11-18 2026-12-02',
      '2026-11-03 2026-12-02',
    ]);
  });

  it('keeps Sunday in the week that began the Monday before', () => {
    expect(ranges(new Date(2026, 11, 6))[2]).toBe('2026-11-30 2026-12-06');
  });
});

describe('searchPayments', () => {
  const list = [
    { worker_name: 'Alice Uwase', reference: 'MP123' },
    { worker_name: 'Bosco', reference: null },
  ] as Parameters<typeof searchPayments>[0];

  it('matches the worker or the transaction number, whatever the capitals', () => {
    expect(searchPayments(list, 'uwase ali')).toHaveLength(1);
    expect(searchPayments(list, 'mp123')[0]?.worker_name).toBe('Alice Uwase');
    expect(searchPayments(list, ' ')).toHaveLength(2);
    expect(searchPayments(list, 'zzz')).toHaveLength(0);
  });
});

describe('owedRows', () => {
  it('lists who is owed under a header, with their phone and station', () => {
    const rows = owedRows(
      [
        {
          worker_id: 'a',
          full_name: 'Alice',
          days: 2,
          oldest_date: '2026-12-01',
          amount: '4000.00',
        },
      ],
      [{ id: 'a', facility_id: 's', task: null, phone: '0788000000' }] as Parameters<
        typeof owedRows
      >[1],
      { s: 'Kinigi' },
    );
    expect(rows[0]?.[6]).toBe('Owed (RWF)');
    expect(rows[1]).toEqual(['Alice', 'Kinigi', '', '0788000000', '2', '2026-12-01', '4000.00']);
  });
});

describe('workerStats', () => {
  const day = (work_date: string, extra: Partial<LabourAttendanceRow> = {}) =>
    ({
      id: work_date,
      worker_id: 'a',
      work_date,
      day_part: 'full',
      task: 'Sorting',
      amount: '1000.00',
      payment_id: 'p',
      ...extra,
    }) as LabourAttendanceRow;
  const paid = (id: string, worker_id: string, paid_at: string) =>
    ({ id, worker_id, paid_at, amount: '1500.00' }) as LabourPayment;
  const range = { from: '2026-11-16', to: '2026-12-03' };

  const stats = workerStats(
    'a',
    [
      day('2026-10-01', { payment_id: null }),
      day('2026-11-17'),
      day('2026-12-01', { day_part: 'half', amount: '500.00', task: null, payment_id: null }),
      day('2026-12-02', { worker_id: 'b' }),
    ],
    [
      paid('p1', 'a', '2026-11-20T12:00:00Z'),
      paid('p2', 'b', '2026-11-20T12:00:00Z'),
      paid('p3', 'a', '2026-10-02T12:00:00Z'),
    ],
    range,
  );

  it('counts only their days in the period', () => {
    expect(stats).toMatchObject({ days: 1.5, fullDays: 1, halfDays: 1 });
    expect(stats).toMatchObject({ earnedCents: 150_000, averageCents: 75_000 });
    expect(stats.worked.map((a) => a.work_date)).toEqual(['2026-12-01', '2026-11-17']);
  });
  it('owes every unpaid day, however old', () => {
    expect(stats).toMatchObject({ owedCents: 150_000, owedDays: 2 });
  });
  it('adds up their payments in the period', () => {
    expect(stats.payments.map((p) => p.id)).toEqual(['p1']);
    expect(stats.receivedCents).toBe(150_000);
  });
  it('groups by week, empty weeks too, and by task', () => {
    expect(stats.weeks).toEqual([
      { start: '2026-11-16', cents: 100_000 },
      { start: '2026-11-23', cents: 0 },
      { start: '2026-11-30', cents: 50_000 },
    ]);
    expect(stats.tasks).toEqual([
      { task: 'Sorting', days: 1, cents: 100_000 },
      { task: null, days: 0.5, cents: 50_000 },
    ]);
  });
  it('is all zeros for somebody who never came', () => {
    expect(workerStats('z', [], [], range)).toMatchObject({ days: 0, averageCents: 0 });
  });
});
