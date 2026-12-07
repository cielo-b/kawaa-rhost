/**
 * Reading a station's daily labour: what it cost, who is still owed, and how a
 * payment was made. Amounts arrive as strings and stay strings until shown.
 */
import { dateInput, inRange, lastDays } from './datetime';
import { formatAmount, formatPrice, parseAmount } from './money';
import type {
  LabourAttendanceRow,
  LabourOwed,
  LabourPayment,
  LabourReport,
  LabourWorker,
} from './models';

/**
 * Daily workers are paid in the local currency. The contract carries no
 * currency for the organization (seasons do, but labour belongs to none), and
 * Rwanda is the only country the API serves.
 */
export const LABOUR_CURRENCY = 'RWF';

export function formatMoney(apiAmount: string): string {
  return `${formatPrice(apiAmount, LABOUR_CURRENCY)} ${LABOUR_CURRENCY}`;
}

/** What is owed in all, in the API's format; unreadable amounts count as nothing. */
export function owedTotal(owed: { amount: string }[]): string {
  const cents = owed.reduce((sum, o) => sum + (parseAmount(o.amount) ?? 0), 0);
  return `${Math.floor(cents / 100)}.${String(cents % 100).padStart(2, '0')}`;
}

export const METHOD_LABELS: Record<LabourPayment['method'], string> = {
  cash: 'Cash',
  mobile_money: 'Mobile money',
};

/** Cost per kilo of coffee weighed in, or a dash while nothing was weighed. */
export function costPerKg(apiAmount: string | null): string {
  return apiAmount === null ? '—' : `${formatMoney(apiAmount)}/kg`;
}

export type WorkerStatusFilter = 'all' | 'active' | 'inactive';

/**
 * The workers on the register that match what was typed (a name, a task or part
 * of a phone number, in any case) and the chosen status.
 */
export function filterWorkers(
  workers: LabourWorker[],
  { search, status }: { search: string; status: WorkerStatusFilter },
): LabourWorker[] {
  const q = search.trim().toLowerCase();
  return workers.filter((w) => {
    if (status !== 'all' && w.status !== status) return false;
    if (q === '') return true;
    return [w.full_name, w.task ?? '', w.phone ?? ''].some((text) =>
      text.toLowerCase().includes(q),
    );
  });
}

// --- The week sheet: names down the side, Monday to Sunday across ------------

const parseDay = (day: string) => {
  const [y, m, d] = day.split('-').map(Number);
  return new Date(y!, m! - 1, d!);
};

export function addDays(day: string, by: number): string {
  const d = parseDay(day);
  d.setDate(d.getDate() + by);
  return dateInput(d);
}

/** The Monday of the week a day falls in. */
export function weekStart(day: string): string {
  return addDays(day, -((parseDay(day).getDay() + 6) % 7));
}

/** Monday to Sunday of the week that starts on `start`. */
export function weekDays(start: string): string[] {
  return Array.from({ length: 7 }, (_, i) => addDays(start, i));
}

export type DayPart = 'full' | 'half' | 'none';

export interface WeekCell {
  date: string;
  part: DayPart;
  paid: boolean;
  cents: number;
}

export interface WeekRow {
  worker: LabourWorker;
  cells: WeekCell[];
  /** A full day counts one, a half day a half. */
  days: number;
  cents: number;
  /** What is unpaid of it. */
  owedCents: number;
}

export interface WeekSheet {
  days: string[];
  rows: WeekRow[];
  /** How many people worked each day. */
  perDay: number[];
  totalCents: number;
  owedCents: number;
}

function withTotals(days: string[], rows: WeekRow[]): WeekSheet {
  return {
    days,
    rows,
    perDay: days.map((_, i) => rows.filter((r) => r.cells[i]!.part !== 'none').length),
    totalCents: rows.reduce((n, r) => n + r.cents, 0),
    owedCents: rows.reduce((n, r) => n + r.owedCents, 0),
  };
}

/**
 * Each worker's week from the attendance rows. A worker no longer on the register
 * (inactive) still appears if they worked that week.
 */
export function buildWeek(
  workers: LabourWorker[],
  attendance: LabourAttendanceRow[],
  start: string,
): WeekSheet {
  const days = weekDays(start);
  const byWorkerDay = new Map(attendance.map((a) => [`${a.worker_id}|${a.work_date}`, a]));
  const rows = workers
    .filter((w) => w.status === 'active' || days.some((d) => byWorkerDay.has(`${w.id}|${d}`)))
    .sort((a, b) => a.full_name.localeCompare(b.full_name))
    .map((worker): WeekRow => {
      const cells = days.map((date): WeekCell => {
        const a = byWorkerDay.get(`${worker.id}|${date}`);
        return {
          date,
          part: a?.day_part ?? 'none',
          paid: a?.payment_id != null,
          cents: a ? (parseAmount(a.amount) ?? 0) : 0,
        };
      });
      return {
        worker,
        cells,
        days: cells.reduce((n, c) => n + (c.part === 'full' ? 1 : c.part === 'half' ? 0.5 : 0), 0),
        cents: cells.reduce((n, c) => n + c.cents, 0),
        owedCents: cells.reduce((n, c) => n + (c.part !== 'none' && !c.paid ? c.cents : 0), 0),
      };
    });
  return withTotals(days, rows);
}

export type WeekFilter = 'all' | 'worked' | 'owed';

/**
 * The week with only the people who match what was typed (a name or task) and,
 * optionally, those who worked or are still owed for it. The count for each day
 * and the totals are worked out again for who is left.
 */
export function filterWeek(
  sheet: WeekSheet,
  { search, show }: { search: string; show: WeekFilter },
): WeekSheet {
  const q = search.trim().toLowerCase();
  const rows = sheet.rows.filter((r) => {
    if (show === 'worked' && r.days === 0) return false;
    if (show === 'owed' && r.owedCents <= 0) return false;
    return (
      q === '' ||
      r.worker.full_name.toLowerCase().includes(q) ||
      (r.worker.task ?? '').toLowerCase().includes(q)
    );
  });
  return withTotals(sheet.days, rows);
}

export interface DayRange {
  from: string;
  to: string;
}

/** The quick choices of days for the payments list. A week runs from Monday. */
export function paymentRanges(now: Date = new Date()): { label: string; range: DayRange }[] {
  const today = dateInput(now);
  const yesterday = addDays(today, -1);
  return [
    { label: 'Today', range: { from: today, to: today } },
    { label: 'Yesterday', range: { from: yesterday, to: yesterday } },
    { label: 'This week', range: { from: weekStart(today), to: today } },
    ...[7, 15, 30].map((days) => ({ label: `${days} days`, range: lastDays(days, now) })),
  ];
}

/** The payments to a worker, or with a transaction number, matching every word typed. */
export function searchPayments(payments: LabourPayment[], search: string): LabourPayment[] {
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  return payments.filter((p) => {
    const text = `${p.worker_name} ${p.reference ?? ''}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

/** Who is still to be paid, as rows for a spreadsheet, with how to reach each from the register. */
export function owedRows(
  owed: LabourOwed[],
  workers: LabourWorker[],
  stationName: Record<string, string>,
): string[][] {
  const byId = new Map(workers.map((w) => [w.id, w]));
  return [
    ['Worker', 'Station', 'Task', 'Phone', 'Days', 'Since', `Owed (${LABOUR_CURRENCY})`],
    ...owed.map((o) => {
      const w = byId.get(o.worker_id);
      return [
        o.full_name,
        stationName[w?.facility_id ?? ''] ?? '',
        w?.task ?? '',
        w?.phone ?? '',
        String(o.days),
        o.oldest_date,
        o.amount,
      ];
    }),
  ];
}

export const money = (cents: number): string =>
  `${formatAmount(cents, LABOUR_CURRENCY)} ${LABOUR_CURRENCY}`;

const addAmount = (a: string, b: string): string => (Number(a) + Number(b)).toFixed(2);

/** Several stations' reports as one: costs add, days merge on the date, tasks on the task name. */
export function mergeReports(list: LabourReport[]): LabourReport {
  const days = new Map<string, LabourReport['days'][number]>();
  const tasks = new Map<string, LabourReport['tasks'][number]>();
  let cost = '0';
  let paid = '0';
  let owed = '0';
  let receivedKg = 0;
  for (const r of list) {
    cost = addAmount(cost, r.cost);
    paid = addAmount(paid, r.paid);
    owed = addAmount(owed, r.owed);
    receivedKg += Number(r.received_kg);
    for (const d of r.days) {
      const have = days.get(d.work_date);
      days.set(
        d.work_date,
        have
          ? {
              ...have,
              workers: have.workers + d.workers,
              cost: addAmount(have.cost, d.cost),
              closed: have.closed && d.closed,
            }
          : d,
      );
    }
    for (const t of r.tasks) {
      const have = tasks.get(t.task ?? '');
      tasks.set(
        t.task ?? '',
        have
          ? {
              ...have,
              worker_days: have.worker_days + t.worker_days,
              cost: addAmount(have.cost, t.cost),
            }
          : t,
      );
    }
  }
  // Keep the order the API gave: oldest first or newest first.
  const firstDays = list.find((r) => r.days.length > 1)?.days ?? [];
  const order =
    firstDays.length > 1 && (firstDays[0]?.work_date ?? '') > (firstDays[1]?.work_date ?? '')
      ? 1
      : -1;
  return {
    facility_id: '',
    from: list[0]?.from ?? '',
    to: list[0]?.to ?? '',
    cost,
    paid,
    owed,
    received_kg: receivedKg.toFixed(3),
    cost_per_kg: receivedKg > 0 ? (Number(cost) / receivedKg).toFixed(2) : null,
    days: [...days.values()].sort((a, b) => (a.work_date < b.work_date ? -order : order)),
    tasks: [...tasks.values()],
  };
}

// --- One worker's figures ----------------------------------------------------

export interface WorkerStats {
  /** A full day counts one, a half day a half. */
  days: number;
  fullDays: number;
  halfDays: number;
  earnedCents: number;
  /** What a day they came earned on average, half days included. */
  averageCents: number;
  /** Unpaid days of any date, not only those in the period. */
  owedCents: number;
  owedDays: number;
  /** Money handed over in the period, whichever days it was for. */
  receivedCents: number;
  /** The days worked in the period, newest first. */
  worked: LabourAttendanceRow[];
  /** The payments made in the period, newest first. */
  payments: LabourPayment[];
  /** Earnings week by week, oldest first, weeks without work included. */
  weeks: { start: string; cents: number }[];
  /** What the days went on, the best paid task first. */
  tasks: { task: string | null; days: number; cents: number }[];
}

const dayValue = (a: LabourAttendanceRow) => (a.day_part === 'full' ? 1 : 0.5);
const cents = (a: { amount: string }) => parseAmount(a.amount) ?? 0;

/**
 * One worker's figures over a period, from a station's attendance (which should
 * also hold the older unpaid days) and its payments.
 */
export function workerStats(
  workerId: string,
  attendance: LabourAttendanceRow[],
  payments: LabourPayment[],
  { from, to }: DayRange,
): WorkerStats {
  const theirs = attendance.filter((a) => a.worker_id === workerId);
  const worked = theirs
    .filter((a) => a.work_date >= from && a.work_date <= to)
    .sort((a, b) => b.work_date.localeCompare(a.work_date));
  const unpaid = theirs.filter((a) => a.payment_id === null);
  const received = payments
    .filter((p) => p.worker_id === workerId && inRange(p.paid_at, from, to))
    .sort((a, b) => b.paid_at.localeCompare(a.paid_at));

  const weeks = new Map<string, number>();
  for (let week = weekStart(from); week <= to; week = addDays(week, 7)) weeks.set(week, 0);
  const tasks = new Map<string | null, { task: string | null; days: number; cents: number }>();
  for (const a of worked) {
    const week = weekStart(a.work_date);
    weeks.set(week, (weeks.get(week) ?? 0) + cents(a));
    const t = tasks.get(a.task) ?? { task: a.task, days: 0, cents: 0 };
    tasks.set(a.task, { task: a.task, days: t.days + dayValue(a), cents: t.cents + cents(a) });
  }

  const sum = (list: { amount: string }[]) => list.reduce((n, x) => n + cents(x), 0);
  const earnedCents = sum(worked);
  return {
    days: worked.reduce((n, a) => n + dayValue(a), 0),
    fullDays: worked.filter((a) => a.day_part === 'full').length,
    halfDays: worked.filter((a) => a.day_part === 'half').length,
    earnedCents,
    averageCents: worked.length ? Math.round(earnedCents / worked.length) : 0,
    owedCents: sum(unpaid),
    owedDays: unpaid.length,
    receivedCents: sum(received),
    worked,
    payments: received,
    weeks: [...weeks].map(([start, c]) => ({ start, cents: c })),
    tasks: [...tasks.values()].sort((a, b) => b.cents - a.cents),
  };
}
