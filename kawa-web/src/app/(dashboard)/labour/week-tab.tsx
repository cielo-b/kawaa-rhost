'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Banner, Card, Loading, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { dateInput } from '@/lib/datetime';
import {
  addDays,
  buildWeek,
  filterWeek,
  money,
  weekStart,
  type WeekCell,
  type WeekFilter,
} from '@/lib/labour';
import type { LabourAttendanceRange, LabourWorker } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';
const DOW = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

const dayLabel = (day: string) =>
  new Date(`${day}T00:00:00`).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });

/**
 * One cell of the timesheet. The mark is never the only signal: a screen reader
 * hears "Full day, paid", and the colour only repeats what the text says.
 */
function Mark({ cell }: { cell: WeekCell }) {
  if (cell.part === 'none') {
    return (
      <>
        <span aria-hidden="true" className="text-line">
          –
        </span>
        <span className="sr-only">Absent</span>
      </>
    );
  }
  return (
    <>
      <span
        aria-hidden="true"
        className={`text-lg font-bold ${cell.paid ? 'text-ok' : 'text-brand-dark'}`}
      >
        {cell.part === 'full' ? '✓' : '½'}
      </span>
      <span className="sr-only">
        {cell.part === 'full' ? 'Full day' : 'Half day'}, {cell.paid ? 'paid' : 'not yet paid'}
      </span>
    </>
  );
}

/**
 * The week as a timesheet: each worker's name with Monday to Sunday across, and
 * what the week cost. It reads the attendance for one week at a time, so a
 * manager can step back through the weeks and see who worked when.
 */
export function WeekTab({ facilityId, workers }: { facilityId: string; workers: LabourWorker[] }) {
  const today = dateInput(new Date());
  const [start, setStart] = useState(() => weekStart(today));
  const [search, setSearch] = useState('');
  const [show, setShow] = useState<WeekFilter>('all');

  const range = useResource<LabourAttendanceRange | null>(
    () =>
      api.get<LabourAttendanceRange>('/labour/attendance-range', {
        facility_id: facilityId,
        from: start,
        to: addDays(start, 6),
      }),
    null,
    [facilityId, start],
  );

  const sheet = buildWeek(workers, range.value?.items ?? [], start);
  const shown = filterWeek(sheet, { search, show });
  const filtering = search.trim() !== '' || show !== 'all';
  const closed = new Set(range.value?.closed_dates ?? []);
  const thisWeek = start === weekStart(today);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <div className="flex flex-wrap items-end gap-3">
          <div className="flex items-center gap-2">
            <Button size="sm" variant="ghost" onPress={() => setStart(addDays(start, -7))}>
              <span aria-hidden="true">‹</span> Previous week
            </Button>
            <p className="min-w-44 text-center text-base font-bold text-ink" aria-live="polite">
              {dayLabel(start)} – {dayLabel(addDays(start, 6))}
              {thisWeek ? (
                <span className="block text-xs font-semibold text-muted">This week</span>
              ) : null}
            </p>
            <Button
              size="sm"
              variant="ghost"
              disabled={thisWeek}
              onPress={() => setStart(addDays(start, 7))}
            >
              Next week <span aria-hidden="true">›</span>
            </Button>
            {thisWeek ? null : (
              <Button size="sm" variant="secondary" onPress={() => setStart(weekStart(today))}>
                This week
              </Button>
            )}
          </div>
          <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
            Search workers
            <input
              type="search"
              value={search}
              placeholder="Name or task"
              autoComplete="off"
              className={FILTER_CLASS}
              onChange={(e) => setSearch(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            Show
            <select
              value={show}
              className={FILTER_CLASS}
              onChange={(e) => setShow(e.target.value as WeekFilter)}
            >
              <option value="all">Everyone</option>
              <option value="worked">Worked this week</option>
              <option value="owed">Still owed</option>
            </select>
          </label>
          {filtering ? (
            <>
              <p className="self-center text-sm text-muted" role="status">
                Showing {shown.rows.length} of {sheet.rows.length}
              </p>
              <Button
                size="sm"
                variant="ghost"
                onPress={() => {
                  setSearch('');
                  setShow('all');
                }}
              >
                Clear filters
              </Button>
            </>
          ) : null}
        </div>
      </Card>

      {range.error ? <Banner kind="danger">{errorMessage(range.error)}</Banner> : null}
      {range.isLoading && !range.value ? (
        <Loading label="Loading the week…" />
      ) : (
        <Card padded={false}>
          <Table caption={`Attendance for the week of ${dayLabel(start)}`}>
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Worker
                </th>
                {shown.days.map((day, i) => (
                  <th
                    key={day}
                    scope="col"
                    className={`${TH} text-center ${day === today ? 'bg-brand-soft text-brand-dark' : ''}`}
                  >
                    {DOW[i]}
                    <span className="block text-sm font-bold tracking-normal text-ink normal-case">
                      {dayLabel(day)}
                    </span>
                    {closed.has(day) ? (
                      <span className="mt-1 block">
                        <Tag kind="ok">Closed</Tag>
                      </span>
                    ) : null}
                  </th>
                ))}
                <th scope="col" className={`${TH} text-right`}>
                  Days
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Earned
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Owed
                </th>
              </tr>
            </thead>
            <tbody>
              {shown.rows.length === 0 ? (
                <tr>
                  <td colSpan={11} className={`${TD} text-muted`}>
                    {filtering
                      ? 'Nobody matches these filters this week.'
                      : 'No daily workers yet.'}
                  </td>
                </tr>
              ) : (
                shown.rows.map((r) => (
                  <tr key={r.worker.id}>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {r.worker.full_name}
                      {r.worker.task ? (
                        <span className="block text-xs font-normal text-muted">
                          {r.worker.task}
                        </span>
                      ) : null}
                    </th>
                    {r.cells.map((cell) => (
                      <td
                        key={cell.date}
                        className={`${TD} text-center ${cell.date === today ? 'bg-brand-soft/40' : ''}`}
                      >
                        <Mark cell={cell} />
                      </td>
                    ))}
                    <td className={`${TD} text-right`}>{String(r.days).replace(/\.0$/, '')}</td>
                    <td className={`${TD} text-right`}>{money(r.cents)}</td>
                    <td
                      className={`${TD} text-right font-semibold ${r.owedCents > 0 ? 'text-accent' : 'text-muted'}`}
                    >
                      {r.owedCents > 0 ? money(r.owedCents) : '—'}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
            {shown.rows.length > 0 ? (
              <tfoot>
                <tr className="bg-brand-soft/40">
                  <th scope="row" className={`${TD} font-bold text-ink`}>
                    Worked each day
                  </th>
                  {shown.perDay.map((n, i) => (
                    <td key={shown.days[i]} className={`${TD} text-center font-bold text-ink`}>
                      {n}
                    </td>
                  ))}
                  <td className={TD} />
                  <td className={`${TD} text-right font-bold text-ink`}>
                    {money(shown.totalCents)}
                  </td>
                  <td
                    className={`${TD} text-right font-bold ${shown.owedCents > 0 ? 'text-accent' : 'text-muted'}`}
                  >
                    {shown.owedCents > 0 ? money(shown.owedCents) : '—'}
                  </td>
                </tr>
              </tfoot>
            ) : null}
          </Table>
          <p className="border-t border-line px-4 py-3 text-xs text-muted">
            <span aria-hidden="true" className="font-bold text-brand-dark">
              ✓
            </span>{' '}
            Full day ·{' '}
            <span aria-hidden="true" className="font-bold text-brand-dark">
              ½
            </span>{' '}
            Half day · <span aria-hidden="true">–</span> Absent · green is paid, dark green is
            worked and not yet paid.
          </p>
        </Card>
      )}
    </div>
  );
}
