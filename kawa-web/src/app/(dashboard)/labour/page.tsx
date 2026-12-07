'use client';

import { useState } from 'react';

import { PayForm } from './pay-form';
import { PayMany } from './pay-many';
import { PaymentDates } from './payment-dates';
import { WeekTab } from './week-tab';
import { WorkerForm } from './worker-form';
import { WorkerStatistics } from './worker-statistics';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Tabs } from '@/components/ui/tabs';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { downloadCsv, fileName } from '@/lib/csv';
import { dateInput, inRange, lastDays } from '@/lib/datetime';
import {
  METHOD_LABELS,
  addDays,
  costPerKg,
  filterWorkers,
  formatMoney,
  mergeReports,
  owedRows,
  owedTotal,
  paymentRanges,
  searchPayments,
  type WorkerStatusFilter,
} from '@/lib/labour';
import type { Facility, LabourOwed, LabourPayment, LabourReport, LabourWorker } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { formatKg } from '@/lib/station';

export default function LabourPage() {
  return (
    <Guard permissions={['labour.read']}>
      <Labour />
    </Guard>
  );
}

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

const QUICK_RANGES = [
  { days: 1, label: 'Today' },
  { days: 7, label: '7 days' },
  { days: 15, label: '15 days' },
  { days: 30, label: '30 days' },
];

type Editing = { kind: 'add' } | { kind: 'edit'; worker: LabourWorker } | null;

/**
 * What a station's daily workers cost, who is still owed, and what was paid.
 * Attendance is taken on the phone; here a manager reviews it, locks a day, and
 * keeps the register.
 */
function Labour() {
  const user = useSession();
  const [stationId, setStationId] = useState('');
  const [range, setRange] = useState(() => lastDays(7));
  // The payments list has its own days, today to begin with.
  const [payDays, setPayDays] = useState(() => paymentRanges()[0]!.range);
  const [paySearch, setPaySearch] = useState('');
  const [editing, setEditing] = useState<Editing>(null);
  const [viewing, setViewing] = useState<LabourWorker | null>(null);
  const [reopening, setReopening] = useState<string | null>(null);
  const [paying, setPaying] = useState<LabourOwed | null>(null);
  const [payingMany, setPayingMany] = useState(false);
  const [done, setDone] = useState('');
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState('days');
  const [workerSearch, setWorkerSearch] = useState('');
  const [workerStatus, setWorkerStatus] = useState<WorkerStatusFilter>('all');

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const stations = facilities.value.filter(
    (f) => f.type === 'washing_station' && user.can('labour.read', f.id),
  );
  // '' means every station, combined; the register and closing a day need one station chosen.
  const station = stations.find((s) => s.id === stationId) ?? null;
  const scope = station ? [station.id] : stations.map((s) => s.id);
  const scopeKey = scope.join(',');
  const stationName = Object.fromEntries(stations.map((s) => [s.id, s.name]));
  const showStation = !station && stations.length > 1;

  const report = useResource<LabourReport | null>(
    () =>
      scope.length === 0
        ? Promise.resolve(null)
        : Promise.all(
            scope.map((id) =>
              api.get<LabourReport>('/labour/report', {
                facility_id: id,
                from: range.from,
                to: range.to,
              }),
            ),
          ).then((all) => (all.length === 1 ? (all[0] ?? null) : mergeReports(all))),
    null,
    [scopeKey, range.from, range.to],
  );
  const workers = useResource<LabourWorker[]>(
    () =>
      Promise.all(
        scope.map((id) => api.items<LabourWorker>('/labour/workers', { facility_id: id })),
      ).then((all) => all.flat()),
    [],
    [scopeKey],
  );
  const owed = useResource<LabourOwed[]>(
    () =>
      Promise.all(
        scope.map((id) => api.items<LabourOwed>('/labour/owed', { facility_id: id })),
      ).then((all) => all.flat()),
    [],
    [scopeKey],
  );
  const payments = useResource<LabourPayment[]>(
    () =>
      Promise.all(
        scope.map((id) =>
          // A day either side is asked for, as the server's days may not be this browser's.
          api.all<LabourPayment>('/labour/payments', {
            facility_id: id,
            ...(payDays.from ? { from: addDays(payDays.from, -1) } : {}),
            ...(payDays.to ? { to: addDays(payDays.to, 1) } : {}),
          }),
        ),
      ).then((all) =>
        all
          .flat()
          .filter((p) => inRange(p.paid_at, payDays.from, payDays.to))
          .sort((a, b) => b.paid_at.localeCompare(a.paid_at)),
      ),
    [],
    [scopeKey, payDays.from, payDays.to],
  );

  const canManage = station ? user.can('labour.worker.manage', station.id) : false;
  const canSetRate = station ? user.can('labour.rate.set', station.id) : false;
  const canPay = scope.some((id) => user.can('labour.pay', id));
  const canClose = station ? user.can('labour.close', station.id) : false;

  const reloadAll = () => {
    report.reload();
    workers.reload();
    owed.reload();
    payments.reload();
  };

  async function setClosed(workDate: string, close: boolean, reason = '') {
    if (!station) return;
    setBusy(true);
    setFailure('');
    setDone('');
    try {
      await api.post(`/labour/days/${close ? 'close' : 'reopen'}`, {
        facility_id: station.id,
        work_date: workDate,
        ...(close ? {} : { reason }),
      });
      setDone(close ? `${workDate} closed.` : `${workDate} reopened.`);
      setReopening(null);
      report.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  const r = report.value;
  const workerStation = Object.fromEntries(
    workers.value.map((w) => [w.id, stationName[w.facility_id] ?? '']),
  );
  const owedNow = owedTotal(owed.value);
  const shownPayments = searchPayments(payments.value, paySearch);
  const facilityOf = Object.fromEntries(workers.value.map((w) => [w.id, w.facility_id]));
  // Across several stations, only those at a station this person pays can be ticked.
  const payable = owed.value.filter((o) =>
    user.can('labour.pay', station?.id ?? facilityOf[o.worker_id]),
  );
  /** Some may have been paid before the list was closed, so everything is read again. */
  const closeMany = () => {
    setPayingMany(false);
    reloadAll();
  };
  const shownWorkers = filterWorkers(workers.value, { search: workerSearch, status: workerStatus });
  const filtering = workerSearch.trim() !== '' || workerStatus !== 'all';

  const daysTab = r ? (
    <div className="grid gap-5 lg:grid-cols-3">
      <div className="lg:col-span-2">
        <Card padded={false}>
          <Table caption="Days worked">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Day
                </th>
                <th scope="col" className={TH}>
                  Workers
                </th>
                <th scope="col" className={TH}>
                  Cost
                </th>
                <th scope="col" className={TH}>
                  Status
                </th>
                {canClose ? (
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                ) : null}
              </tr>
            </thead>
            <tbody>
              {r.days.length === 0 ? (
                <tr>
                  <td colSpan={canClose ? 5 : 4} className={`${TD} text-muted`}>
                    Nobody worked in these dates.
                  </td>
                </tr>
              ) : (
                r.days.map((d) => (
                  <tr key={d.work_date}>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {d.work_date}
                    </th>
                    <td className={TD}>{d.workers}</td>
                    <td className={TD}>{formatMoney(d.cost)}</td>
                    <td className={TD}>
                      <Tag kind={d.closed ? 'ok' : 'info'}>{d.closed ? 'Closed' : 'Open'}</Tag>
                    </td>
                    {canClose ? (
                      <td className={TD}>
                        {d.closed ? (
                          reopening === d.work_date ? (
                            <Confirm
                              title={`Reopen ${d.work_date}?`}
                              detail="The clerk can then change who worked. Days already paid stay as paid."
                              confirmLabel="Reopen"
                              reasonLabel="Why is it being reopened?"
                              busy={busy}
                              onConfirm={(reason) => void setClosed(d.work_date, false, reason)}
                              onCancel={() => setReopening(null)}
                            />
                          ) : (
                            <Button
                              size="sm"
                              variant="ghost"
                              onPress={() => setReopening(d.work_date)}
                            >
                              Reopen<span className="sr-only"> {d.work_date}</span>
                            </Button>
                          )
                        ) : (
                          <Button
                            size="sm"
                            variant="secondary"
                            busy={busy}
                            onPress={() => void setClosed(d.work_date, true)}
                          >
                            Close day<span className="sr-only"> {d.work_date}</span>
                          </Button>
                        )}
                      </td>
                    ) : null}
                  </tr>
                ))
              )}
            </tbody>
          </Table>
        </Card>
      </div>
      <Card padded={false}>
        <Table caption="Cost by task">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Task
              </th>
              <th scope="col" className={TH}>
                Days
              </th>
              <th scope="col" className={TH}>
                Cost
              </th>
            </tr>
          </thead>
          <tbody>
            {r.tasks.length === 0 ? (
              <tr>
                <td colSpan={3} className={`${TD} text-muted`}>
                  Nothing yet.
                </td>
              </tr>
            ) : (
              r.tasks.map((t) => (
                <tr key={t.task ?? 'none'}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {t.task ?? 'No task given'}
                  </th>
                  <td className={TD}>{t.worker_days}</td>
                  <td className={TD}>{formatMoney(t.cost)}</td>
                </tr>
              ))
            )}
          </tbody>
        </Table>
      </Card>
    </div>
  ) : report.isLoading ? (
    <Loading label="Loading the report…" />
  ) : report.error ? (
    <Banner kind="danger">{errorMessage(report.error)}</Banner>
  ) : null;

  const owedTab = (
    <div className="flex flex-col gap-4">
      {paying ? (
        <Modal label={`Pay ${paying.full_name}`} size="md" onClose={() => setPaying(null)}>
          <ModalBody title={`Pay ${paying.full_name}`}>
            <PayForm
              key={paying.worker_id}
              worker={paying}
              onClose={() => setPaying(null)}
              onPaid={(message) => {
                setPaying(null);
                setDone(message);
                reloadAll();
              }}
            />
          </ModalBody>
        </Modal>
      ) : null}
      {payingMany ? (
        <Modal label="Pay daily workers" size="md" onClose={closeMany}>
          <ModalBody title="Pay daily workers">
            <PayMany
              workers={payable}
              {...(showStation ? { placeOf: (id: string) => workerStation[id] } : {})}
              onClose={closeMany}
              onDone={(message) => {
                setDone(message);
                closeMany();
              }}
            />
          </ModalBody>
        </Modal>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted">
          Everything owed to workers for days already recorded, whatever the dates above.{' '}
          {canPay
            ? 'Record payments here when the money goes out.'
            : 'The clerk pays it on the phone.'}
        </p>
        <div className="flex flex-wrap gap-2">
          {owed.value.length > 0 ? (
            <Button
              variant="secondary"
              // The register gives each phone and station, so wait for it.
              disabled={owed.isLoading || workers.isLoading}
              onPress={() =>
                downloadCsv(
                  fileName('to pay', station?.name ?? 'all stations', dateInput(new Date())),
                  owedRows(owed.value, workers.value, stationName),
                )
              }
            >
              Export CSV
            </Button>
          ) : null}
          {payable.length > 0 ? (
            <Button
              onPress={() => {
                setDone('');
                setPayingMany(true);
              }}
            >
              Pay several workers
            </Button>
          ) : null}
        </div>
      </div>
      <Card padded={false}>
        <Table caption={`Still to be paid — ${formatMoney(owedNow)} in all`}>
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Worker
              </th>
              {showStation ? (
                <th scope="col" className={TH}>
                  Station
                </th>
              ) : null}
              <th scope="col" className={TH}>
                Days
              </th>
              <th scope="col" className={TH}>
                Since
              </th>
              <th scope="col" className={TH}>
                Owed
              </th>
              {canPay ? (
                <th scope="col" className={TH}>
                  <span className="sr-only">Pay</span>
                </th>
              ) : null}
            </tr>
          </thead>
          <tbody>
            {owed.value.length === 0 ? (
              <tr>
                <td
                  colSpan={(canPay ? 5 : 4) + (showStation ? 1 : 0)}
                  className={`${TD} text-muted`}
                >
                  Everyone has been paid.
                </td>
              </tr>
            ) : (
              owed.value.map((o) => (
                <tr key={o.worker_id}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {o.full_name}
                  </th>
                  {showStation ? <td className={TD}>{workerStation[o.worker_id] ?? '—'}</td> : null}
                  <td className={TD}>{o.days}</td>
                  <td className={TD}>{o.oldest_date}</td>
                  <td className={TD}>{formatMoney(o.amount)}</td>
                  {canPay ? (
                    <td className={TD}>
                      <Button variant="ghost" onPress={() => setPaying(o)}>
                        Pay<span className="sr-only"> {o.full_name}</span>
                      </Button>
                    </td>
                  ) : null}
                </tr>
              ))
            )}
          </tbody>
        </Table>
      </Card>
    </div>
  );

  const paymentsTable = (
    <Card padded={false}>
      <Table caption="Payments in these dates">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              When
            </th>
            {showStation ? (
              <th scope="col" className={TH}>
                Station
              </th>
            ) : null}
            <th scope="col" className={TH}>
              Worker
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
          {shownPayments.length === 0 ? (
            <tr>
              <td colSpan={showStation ? 7 : 6} className={`${TD} text-muted`}>
                {payments.value.length === 0
                  ? 'Nothing was paid in these dates.'
                  : 'No payment matches this search.'}
              </td>
            </tr>
          ) : (
            shownPayments.map((p) => (
              <tr key={p.id}>
                <td className={TD}>{new Date(p.paid_at).toLocaleString()}</td>
                {showStation ? <td className={TD}>{stationName[p.facility_id] ?? '—'}</td> : null}
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {p.worker_name}
                </th>
                <td className={TD}>{p.days}</td>
                <td className={TD}>{formatMoney(p.amount)}</td>
                <td className={TD}>{METHOD_LABELS[p.method]}</td>
                <td className={`${TD} font-mono`}>{p.reference ?? '—'}</td>
              </tr>
            ))
          )}
        </tbody>
      </Table>
    </Card>
  );

  const paymentsTab = (
    <div className="flex flex-col gap-4">
      <PaymentDates value={payDays} onChange={setPayDays} />
      <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
        Search payments
        <input
          type="search"
          value={paySearch}
          placeholder="Worker or transaction number"
          autoComplete="off"
          className={FILTER_CLASS}
          onChange={(e) => setPaySearch(e.target.value)}
        />
      </label>
      {payments.isLoading ? (
        <Loading label="Loading payments…" />
      ) : payments.error ? (
        <Banner kind="danger">{errorMessage(payments.error)}</Banner>
      ) : (
        <>
          <p className="text-sm text-muted" role="status">
            {shownPayments.length === 1 ? '1 payment' : `${shownPayments.length} payments`}
            {paySearch.trim() ? ' found' : ''},{' '}
            <strong className="text-ink">{formatMoney(owedTotal(shownPayments))}</strong> in all
          </p>
          {paymentsTable}
        </>
      )}
    </div>
  );

  const workersTab = (
    <div className="flex flex-col gap-4">
      {editing && station ? (
        <Modal
          label={editing.kind === 'edit' ? `Edit ${editing.worker.full_name}` : 'Add a worker'}
          size="md"
          onClose={() => setEditing(null)}
        >
          <WorkerForm
            key={editing.kind === 'edit' ? editing.worker.id : 'add'}
            facilityId={station.id}
            worker={editing.kind === 'edit' ? editing.worker : undefined}
            canSetRate={canSetRate}
            onClose={() => setEditing(null)}
            onSaved={(message) => {
              setEditing(null);
              setDone(message);
              reloadAll();
            }}
          />
        </Modal>
      ) : null}
      {viewing ? (
        <Modal label={`Statistics for ${viewing.full_name}`} onClose={() => setViewing(null)}>
          <WorkerStatistics key={viewing.id} worker={viewing} onClose={() => setViewing(null)} />
        </Modal>
      ) : null}
      <Card padded={false}>
        <div className="flex items-center justify-between gap-3 px-4 py-3">
          <p className="text-sm text-muted">
            Each person has their own daily rate. A half day pays half.
          </p>
          {canManage ? (
            <Button
              size="sm"
              onPress={() => {
                setDone('');
                setEditing({ kind: 'add' });
              }}
            >
              Add worker
            </Button>
          ) : null}
        </div>
        <div className="flex flex-wrap items-end gap-3 border-t border-line px-4 py-3">
          <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
            Search workers
            <input
              type="search"
              value={workerSearch}
              placeholder="Name, task or phone"
              autoComplete="off"
              className={FILTER_CLASS}
              onChange={(e) => setWorkerSearch(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            Status
            <select
              value={workerStatus}
              className={FILTER_CLASS}
              onChange={(e) => setWorkerStatus(e.target.value as WorkerStatusFilter)}
            >
              <option value="all">All</option>
              <option value="active">Active</option>
              <option value="inactive">Inactive</option>
            </select>
          </label>
          {filtering ? (
            <>
              <p className="self-center text-sm text-muted" role="status">
                Showing {shownWorkers.length} of {workers.value.length}
              </p>
              <Button
                size="sm"
                variant="ghost"
                onPress={() => {
                  setWorkerSearch('');
                  setWorkerStatus('all');
                }}
              >
                Clear filters
              </Button>
            </>
          ) : null}
        </div>
        <Table caption="Daily workers on the register">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Name
              </th>
              {showStation ? (
                <th scope="col" className={TH}>
                  Station
                </th>
              ) : null}
              <th scope="col" className={TH}>
                Task
              </th>
              <th scope="col" className={TH}>
                Phone
              </th>
              <th scope="col" className={TH}>
                Daily rate
              </th>
              <th scope="col" className={TH}>
                Status
              </th>
              <th scope="col" className={TH}>
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shownWorkers.length === 0 ? (
              <tr>
                <td colSpan={6 + (showStation ? 1 : 0)} className={`${TD} text-muted`}>
                  {workers.value.length === 0
                    ? 'No daily workers yet.'
                    : 'No worker matches these filters.'}
                </td>
              </tr>
            ) : (
              shownWorkers.map((w) => (
                <tr key={w.id}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {w.full_name}
                  </th>
                  {showStation ? <td className={TD}>{stationName[w.facility_id] ?? '—'}</td> : null}
                  <td className={TD}>{w.task ?? '—'}</td>
                  <td className={TD}>{w.phone ?? '—'}</td>
                  <td className={TD}>{formatMoney(w.daily_rate)}</td>
                  <td className={TD}>
                    <Tag kind={w.status === 'active' ? 'ok' : 'warn'}>
                      {w.status === 'active' ? 'Active' : 'Inactive'}
                    </Tag>
                  </td>
                  <td className={`${TD} whitespace-nowrap`}>
                    <Button size="sm" variant="ghost" onPress={() => setViewing(w)}>
                      Statistics<span className="sr-only"> for {w.full_name}</span>
                    </Button>
                    {canManage ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        onPress={() => {
                          setDone('');
                          setEditing({ kind: 'edit', worker: w });
                        }}
                      >
                        Edit<span className="sr-only"> {w.full_name}</span>
                      </Button>
                    ) : null}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </Table>
      </Card>
    </div>
  );

  return (
    <>
      <PageHeader
        title="Daily workers"
        subtitle="The casual labour a washing station hires by the day. The clerk takes attendance and pays on the phone; here you review the cost and keep the register."
      />

      {facilities.isLoading ? (
        <Loading label="Loading…" />
      ) : facilities.error ? (
        <Banner kind="danger">{errorMessage(facilities.error)}</Banner>
      ) : stations.length === 0 ? (
        <Empty
          title="No washing station"
          hint="You hold no daily-labour access at a washing station."
        />
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <div className="flex flex-wrap items-end gap-3">
              {stations.length > 1 ? (
                <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                  Station
                  <select
                    value={station?.id ?? ''}
                    className={FILTER_CLASS}
                    onChange={(e) => setStationId(e.target.value)}
                  >
                    <option value="">All stations</option>
                    {stations.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.name}
                      </option>
                    ))}
                  </select>
                </label>
              ) : (
                <span className="self-center text-base font-bold text-ink">
                  {stations[0]?.name}
                </span>
              )}
              <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                From
                <input
                  type="date"
                  value={range.from}
                  max={range.to || undefined}
                  className={FILTER_CLASS}
                  onChange={(e) => setRange({ ...range, from: e.target.value })}
                />
              </label>
              <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                To
                <input
                  type="date"
                  value={range.to}
                  min={range.from || undefined}
                  className={FILTER_CLASS}
                  onChange={(e) => setRange({ ...range, to: e.target.value })}
                />
              </label>
              <div className="flex gap-2">
                {QUICK_RANGES.map((q) => {
                  const next = lastDays(q.days);
                  const active = next.from === range.from && next.to === range.to;
                  return (
                    <Button
                      key={q.days}
                      size="sm"
                      variant={active ? 'primary' : 'ghost'}
                      onPress={() => setRange(next)}
                    >
                      {q.label}
                      {active ? <span className="sr-only"> (selected)</span> : null}
                    </Button>
                  );
                })}
              </div>
            </div>
          </Card>

          {r ? (
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <Stat label="Labour cost" value={formatMoney(r.cost)} />
              <Stat label="Paid" value={formatMoney(r.paid)} />
              <Stat label="Still owed" value={formatMoney(owedNow)} note="All days not yet paid" />
              <Stat
                label="Cost per kg weighed in"
                value={costPerKg(r.cost_per_kg)}
                note={`${formatKg(Number(r.received_kg))} weighed in`}
              />
            </div>
          ) : null}

          {done ? <Banner kind="ok">{done}</Banner> : null}
          {failure ? <Banner kind="danger">{failure}</Banner> : null}

          <Tabs
            label="Daily workers"
            value={tab}
            onChange={setTab}
            items={[
              { id: 'days', label: 'Days', content: daysTab },
              ...(station
                ? [
                    {
                      id: 'week',
                      label: 'Week',
                      content: <WeekTab facilityId={station.id} workers={workers.value} />,
                    },
                  ]
                : []),
              { id: 'owed', label: 'To pay', count: owed.value.length, content: owedTab },
              {
                id: 'payments',
                label: 'Payments',
                ...(payments.isLoading ? {} : { count: payments.value.length }),
                content: paymentsTab,
              },
              { id: 'workers', label: 'Workers', count: workers.value.length, content: workersTab },
            ]}
          />
        </div>
      )}
    </>
  );
}

function Stat({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <Card>
      <p className="text-sm font-semibold text-muted">{label}</p>
      <p className="mt-1 text-2xl font-bold text-ink">{value}</p>
      {note ? <p className="mt-1 text-xs text-muted">{note}</p> : null}
    </Card>
  );
}
