'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Loading, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import {
  METHOD_LABELS,
  addDays,
  formatMoney,
  money,
  workerStats,
  type WorkerStats,
} from '@/lib/labour';
import type { LabourAttendanceRange, LabourPayment, LabourWorker } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

/** The API reads at most 92 days of attendance at once. */
const PERIODS = [7, 30, 90];

const shortDay = (day: string) =>
  new Date(`${day}T00:00:00`).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });

const count = (days: number) => days.toLocaleString('en-US', { maximumFractionDigits: 1 });

/** One daily worker: how much they came, what they earned and were paid, and what is still owed. */
export function WorkerStatistics({
  worker,
  onClose,
}: {
  worker: LabourWorker;
  onClose: () => void;
}) {
  const [period, setPeriod] = useState(30);
  const range = lastDays(period);

  const stats = useResource<WorkerStats | null>(
    async () => {
      const [attendance, payments] = await Promise.all([
        api.get<LabourAttendanceRange>('/labour/attendance-range', {
          facility_id: worker.facility_id,
          ...range,
          include_unpaid: true,
        }),
        // A day either side is asked for, as the server's days may not be this browser's.
        api.all<LabourPayment>('/labour/payments', {
          facility_id: worker.facility_id,
          from: addDays(range.from, -1),
          to: addDays(range.to, 1),
        }),
      ]);
      return workerStats(worker.id, attendance.items, payments, range);
    },
    null,
    [worker.id, range.from, range.to],
  );

  // Figures of another period are not shown under this one's name.
  const s = stats.isLoading ? null : stats.value;

  return (
    <section className="flex flex-col gap-4 p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-base font-bold text-ink">{worker.full_name}</h2>
          <p className="text-sm text-muted">
            {worker.task ?? 'No usual task'} · {formatMoney(worker.daily_rate)} a day
            {worker.phone ? ` · ${worker.phone}` : ''}
          </p>
        </div>
        <Button size="sm" variant="ghost" onPress={onClose}>
          Close
        </Button>
      </div>

      <div className="flex flex-wrap gap-2" role="group" aria-label="Period">
        {PERIODS.map((days) => (
          <Button
            key={days}
            size="sm"
            variant={days === period ? 'primary' : 'ghost'}
            onPress={() => setPeriod(days)}
          >
            Last {days} days
            {days === period ? <span className="sr-only"> (selected)</span> : null}
          </Button>
        ))}
      </div>

      {stats.isLoading ? (
        <Loading label="Loading the figures…" />
      ) : stats.error ? (
        <Banner kind="danger">{errorMessage(stats.error)}</Banner>
      ) : s ? (
        <Figures stats={s} />
      ) : null}
    </section>
  );
}

function Figures({ stats }: { stats: WorkerStats }) {
  return (
    <>
      <div className="grid gap-3 sm:grid-cols-2">
        <KpiTile
          label="Days worked"
          value={count(stats.days)}
          hint={`${stats.fullDays} full, ${stats.halfDays} half`}
        />
        <KpiTile
          label="Earned"
          value={money(stats.earnedCents)}
          hint={`${money(stats.averageCents)} on average each time they came`}
        />
        <KpiTile
          label="Paid to them"
          value={money(stats.receivedCents)}
          hint="Handed over in this period"
        />
        <KpiTile
          label="Still owed"
          value={money(stats.owedCents)}
          tone={stats.owedCents > 0 ? 'warn' : 'ok'}
          hint={`${stats.owedDays} unpaid ${stats.owedDays === 1 ? 'day' : 'days'}, of any date`}
        />
      </div>

      {stats.worked.length === 0 ? (
        <p className="text-sm text-muted">They did not work in this period.</p>
      ) : (
        <>
          <div>
            <h3 className="mb-2 text-sm font-bold text-ink">Earned each week</h3>
            <Columns
              label="Earned each week, by the week’s Monday"
              format={money}
              rows={stats.weeks.map((w) => ({ label: shortDay(w.start), value: w.cents }))}
            />
          </div>

          <Table caption="By task">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Task
                </th>
                <th scope="col" className={TH}>
                  Days
                </th>
                <th scope="col" className={TH}>
                  Earned
                </th>
              </tr>
            </thead>
            <tbody>
              {stats.tasks.map((t) => (
                <tr key={t.task ?? ''}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {t.task ?? 'No task given'}
                  </th>
                  <td className={TD}>{count(t.days)}</td>
                  <td className={TD}>{money(t.cents)}</td>
                </tr>
              ))}
            </tbody>
          </Table>

          <Table caption="Days worked, newest first">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Day
                </th>
                <th scope="col" className={TH}>
                  Worked
                </th>
                <th scope="col" className={TH}>
                  Task
                </th>
                <th scope="col" className={TH}>
                  Earned
                </th>
                <th scope="col" className={TH}>
                  Paid
                </th>
              </tr>
            </thead>
            <tbody>
              {stats.worked.map((a) => (
                <tr key={a.id}>
                  <th scope="row" className={`${TD} font-semibold whitespace-nowrap text-ink`}>
                    {a.work_date}
                  </th>
                  <td className={TD}>{a.day_part === 'full' ? 'Full day' : 'Half day'}</td>
                  <td className={TD}>{a.task ?? '—'}</td>
                  <td className={TD}>{formatMoney(a.amount)}</td>
                  <td className={TD}>
                    <Tag kind={a.payment_id ? 'ok' : 'warn'}>
                      {a.payment_id ? 'Paid' : 'Not yet'}
                    </Tag>
                  </td>
                </tr>
              ))}
            </tbody>
          </Table>
        </>
      )}

      {stats.payments.length === 0 ? (
        <p className="text-sm text-muted">Nothing was paid to them in this period.</p>
      ) : (
        <Table caption="Payments in this period">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                When
              </th>
              <th scope="col" className={TH}>
                Days
              </th>
              <th scope="col" className={TH}>
                Amount
              </th>
              <th scope="col" className={TH}>
                How
              </th>
              <th scope="col" className={TH}>
                Reference
              </th>
            </tr>
          </thead>
          <tbody>
            {stats.payments.map((p) => (
              <tr key={p.id}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {new Date(p.paid_at).toLocaleString()}
                </th>
                <td className={TD}>{p.days}</td>
                <td className={TD}>{formatMoney(p.amount)}</td>
                <td className={TD}>{METHOD_LABELS[p.method]}</td>
                <td className={`${TD} font-mono`}>{p.reference ?? '—'}</td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </>
  );
}
