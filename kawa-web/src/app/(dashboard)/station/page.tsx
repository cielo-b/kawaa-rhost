'use client';

import { useState } from 'react';

import { CorrectWeightForm } from './correct-form';

import { Guard } from '@/components/guards';
import { Banner, Card, Empty, Loading, PageHeader } from '@/components/ui/layout';
import { Button } from '@/components/ui/button';
import { Modal } from '@/components/ui/modal';
import { Tabs } from '@/components/ui/tabs';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { inRange, lastDays } from '@/lib/datetime';
import type { Dispatch, Facility, Grade } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import {
  filterLoads,
  formatKg,
  loadDay,
  onTheWay,
  sendingSites,
  stockByGrade,
  totalKg,
  weighed,
} from '@/lib/station';

export default function StationPage() {
  return (
    <Guard permissions={['dispatch.receive', 'collection.verify']}>
      <Station />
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

const when = (iso: string | null | undefined) => (iso ? new Date(iso).toLocaleString() : '—');

/** What the receptionist has weighed at a washing station, and what is still coming. */
function Station() {
  const user = useSession();
  const [correcting, setCorrecting] = useState<Dispatch | null>(null);
  const [tab, setTab] = useState('weighed');
  const [done, setDone] = useState('');
  const [stationId, setStationId] = useState('');
  const [range, setRange] = useState(() => lastDays(1));
  const [search, setSearch] = useState('');
  const [siteId, setSiteId] = useState('');

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  // Only the stations they work at here: another role may let them read more sites than that.
  const stations = facilities.value.filter(
    (f) =>
      f.type === 'washing_station' &&
      (user.can('dispatch.receive', f.id) || user.can('collection.verify', f.id)),
  );
  // '' means every station; a chosen station that no longer exists falls back to all.
  const station = stations.find((s) => s.id === stationId) ?? null;
  const stationKey = station?.id ?? '';
  const showStation = !station && stations.length > 1;
  const stationIds = stations.map((s) => s.id).join(',');

  const gradeList = useResource<Grade[]>(() => api.items<Grade>('/grades'), [], []);
  const dispatches = useResource<Dispatch[]>(
    () =>
      stationKey
        ? api.all<Dispatch>('/dispatches', { to_facility_id: stationKey })
        : stations.length > 0
          ? api.all<Dispatch>('/dispatches')
          : Promise.resolve([]),
    [],
    [stationKey, stationIds],
  );

  const canCorrectAt = (id: string) => user.can('dispatch.correct', id);
  const canCorrectHere = station
    ? canCorrectAt(station.id)
    : stations.some((s) => canCorrectAt(s.id));
  const stationNames = new Set(stations.map((s) => s.id));
  const inDates = dispatches.value.filter(
    (l) => stationNames.has(l.to_facility_id ?? '') && inRange(loadDay(l), range.from, range.to),
  );
  const sites = sendingSites(inDates);
  // A site chosen for another station, or one with no loads in these dates, no longer applies.
  const fromId = sites.some((x) => x.id === siteId) ? siteId : '';
  const loads = filterLoads(inDates, { search, fromId });
  const filtering = search.trim() !== '' || fromId !== '';
  const received = weighed(loads);
  const coming = onTheWay(loads);
  const grades = stockByGrade(loads);

  return (
    <>
      <PageHeader
        title="At the washing station"
        subtitle="Coffee the receptionist has weighed on the days you choose (today to begin with), by grade, and loads sent in that time that are still on the road."
      />

      {facilities.isLoading ? (
        <Loading label="Loading…" />
      ) : facilities.error ? (
        <Banner kind="danger">{errorMessage(facilities.error)}</Banner>
      ) : stations.length === 0 ? (
        <Empty title="No washing station" hint="Add a site of type washing station first." />
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <div className="flex flex-wrap items-center gap-4">
              {stations.length > 1 ? (
                <label className="flex items-center gap-2 text-sm font-semibold text-ink">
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
                <span className="text-sm font-semibold text-ink">{stations[0]?.name}</span>
              )}
            </div>
            <fieldset className="mt-4 flex flex-wrap items-end gap-3 border-0 p-0">
              <legend className="sr-only">Dates</legend>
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
              {QUICK_RANGES.map((q) => {
                const r = lastDays(q.days);
                const active = r.from === range.from && r.to === range.to;
                return (
                  <Button
                    key={q.days}
                    size="sm"
                    variant={active ? 'primary' : 'ghost'}
                    onPress={() => setRange(r)}
                  >
                    {q.label}
                    {active ? <span className="sr-only"> (selected)</span> : null}
                  </Button>
                );
              })}
            </fieldset>
            <div className="mt-4 flex flex-wrap items-end gap-3 border-t border-line pt-4">
              <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
                Search loads
                <input
                  type="search"
                  value={search}
                  placeholder="Slip number, site or transporter"
                  autoComplete="off"
                  className={FILTER_CLASS}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                Sent from
                <select
                  value={fromId}
                  className={FILTER_CLASS}
                  onChange={(e) => setSiteId(e.target.value)}
                >
                  <option value="">All sites</option>
                  {sites.map((x) => (
                    <option key={x.id} value={x.id}>
                      {x.name}
                    </option>
                  ))}
                </select>
              </label>
              {filtering ? (
                <>
                  <p className="self-center text-sm text-muted" role="status">
                    Showing {loads.length} of {inDates.length} loads
                  </p>
                  <Button
                    size="sm"
                    variant="ghost"
                    onPress={() => {
                      setSearch('');
                      setSiteId('');
                    }}
                  >
                    Clear filters
                  </Button>
                </>
              ) : null}
            </div>
          </Card>

          {dispatches.isLoading ? (
            <Loading label="Loading loads…" />
          ) : dispatches.error ? (
            <Banner kind="danger">{errorMessage(dispatches.error)}</Banner>
          ) : (
            <>
              <div className="grid gap-4 sm:grid-cols-3">
                <Stat label="Weighed at the station" value={formatKg(totalKg(loads))} />
                <Stat label="Loads weighed" value={String(received.length)} />
                <Stat label="Loads on the way" value={String(coming.length)} />
              </div>

              {done ? <Banner kind="ok">{done}</Banner> : null}
              {correcting ? (
                <Modal
                  label={`Correct the weight of ${correcting.slip_number}`}
                  size="md"
                  onClose={() => setCorrecting(null)}
                >
                  <CorrectWeightForm
                    key={correcting.id}
                    load={correcting}
                    grades={gradeList.value}
                    onClose={() => setCorrecting(null)}
                    onSaved={(message) => {
                      setCorrecting(null);
                      setDone(message);
                      dispatches.reload();
                    }}
                  />
                </Modal>
              ) : null}

              <Tabs
                label="Loads at the station"
                value={tab}
                onChange={setTab}
                items={[
                  {
                    id: 'weighed',
                    label: 'Weighed loads',
                    count: received.length,
                    content: (
                      <Card padded={false}>
                        <Table caption="Loads weighed at the station">
                          <thead>
                            <tr>
                              <th scope="col" className={TH}>
                                Slip
                              </th>
                              {showStation ? (
                                <th scope="col" className={TH}>
                                  Station
                                </th>
                              ) : null}
                              <th scope="col" className={TH}>
                                From
                              </th>
                              <th scope="col" className={TH}>
                                Transporter
                              </th>
                              <th scope="col" className={TH}>
                                Weighed
                              </th>
                              <th scope="col" className={TH}>
                                Sacks
                              </th>
                              <th scope="col" className={TH}>
                                When
                              </th>
                              {canCorrectHere ? (
                                <th scope="col" className={TH}>
                                  <span className="sr-only">Actions</span>
                                </th>
                              ) : null}
                            </tr>
                          </thead>
                          <tbody>
                            {received.length === 0 ? (
                              <tr>
                                <td
                                  colSpan={(canCorrectHere ? 7 : 6) + (showStation ? 1 : 0)}
                                  className={`${TD} text-muted`}
                                >
                                  {filtering
                                    ? 'No weighed load matches these filters.'
                                    : 'No loads weighed in these dates.'}
                                </td>
                              </tr>
                            ) : (
                              received.map((l) => (
                                <tr key={l.id}>
                                  <th
                                    scope="row"
                                    className={`${TD} font-mono font-semibold text-ink`}
                                  >
                                    {l.slip_number}
                                  </th>
                                  {showStation ? (
                                    <td className={TD}>{l.to_facility_name}</td>
                                  ) : null}
                                  <td className={TD}>{l.from_facility_name}</td>
                                  <td className={TD}>{l.transporter_name}</td>
                                  <td className={TD}>
                                    {formatKg(Number(l.received_kg))}
                                    {(l.lines ?? []).length > 0 ? (
                                      <span className="block text-xs text-muted">
                                        {(l.lines ?? [])
                                          .map(
                                            (x) =>
                                              `${x.grade_name} ${formatKg(Number(x.received_kg))}`,
                                          )
                                          .join(' · ')}
                                      </span>
                                    ) : null}
                                  </td>
                                  <td className={TD}>{l.received_sacks ?? '—'}</td>
                                  <td className={TD}>{when(l.received_at)}</td>
                                  {canCorrectHere ? (
                                    <td className={TD}>
                                      {canCorrectAt(l.to_facility_id ?? '') ? (
                                        <Button
                                          size="sm"
                                          variant="ghost"
                                          onPress={() => {
                                            setDone('');
                                            setCorrecting(l);
                                          }}
                                        >
                                          Correct weight
                                        </Button>
                                      ) : null}
                                    </td>
                                  ) : null}
                                </tr>
                              ))
                            )}
                          </tbody>
                        </Table>
                      </Card>
                    ),
                  },
                  {
                    id: 'grades',
                    label: 'By grade',
                    content: (
                      <Card padded={false}>
                        <Table caption="Weighed coffee by grade">
                          <thead>
                            <tr>
                              <th scope="col" className={TH}>
                                Grade
                              </th>
                              <th scope="col" className={TH}>
                                Weighed
                              </th>
                            </tr>
                          </thead>
                          <tbody>
                            {grades.length === 0 ? (
                              <tr>
                                <td colSpan={2} className={`${TD} text-muted`}>
                                  {filtering
                                    ? 'No weighed load matches these filters.'
                                    : 'Nothing weighed in these dates.'}
                                </td>
                              </tr>
                            ) : (
                              grades.map((g) => (
                                <tr key={g.name ?? 'total-only'}>
                                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                                    {g.name ?? 'Weighed as a total only'}
                                  </th>
                                  <td className={TD}>{formatKg(g.kg)}</td>
                                </tr>
                              ))
                            )}
                          </tbody>
                        </Table>
                      </Card>
                    ),
                  },
                  {
                    id: 'coming',
                    label: 'On the way',
                    count: coming.length,
                    content:
                      coming.length > 0 ? (
                        <Card padded={false}>
                          <Table caption="Loads on the way">
                            <thead>
                              <tr>
                                <th scope="col" className={TH}>
                                  Slip
                                </th>
                                {showStation ? (
                                  <th scope="col" className={TH}>
                                    Station
                                  </th>
                                ) : null}
                                <th scope="col" className={TH}>
                                  From
                                </th>
                                <th scope="col" className={TH}>
                                  Transporter
                                </th>
                                <th scope="col" className={TH}>
                                  Sent
                                </th>
                              </tr>
                            </thead>
                            <tbody>
                              {coming.map((l) => (
                                <tr key={l.id}>
                                  <th
                                    scope="row"
                                    className={`${TD} font-mono font-semibold text-ink`}
                                  >
                                    {l.slip_number}
                                  </th>
                                  {showStation ? (
                                    <td className={TD}>{l.to_facility_name}</td>
                                  ) : null}
                                  <td className={TD}>{l.from_facility_name}</td>
                                  <td className={TD}>{l.transporter_name}</td>
                                  <td className={TD}>{when(l.dispatched_at)}</td>
                                </tr>
                              ))}
                            </tbody>
                          </Table>
                        </Card>
                      ) : (
                        <Empty
                          title="Nothing on the way"
                          hint="Loads sent to this station that have not been weighed yet appear here."
                        />
                      ),
                  },
                ]}
              />
            </>
          )}
        </div>
      )}
    </>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <Card>
      <p className="text-sm font-semibold text-muted">{label}</p>
      <p className="mt-1 text-2xl font-bold text-ink">{value}</p>
    </Card>
  );
}
