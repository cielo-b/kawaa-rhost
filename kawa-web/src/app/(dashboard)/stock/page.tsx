'use client';

import { useState } from 'react';

import { BagForm } from './bag-form';
import { MoveForm } from './move-form';
import { RequestsTab } from './requests-tab';
import { SalesTab } from './sales-tab';
import { AttentionCard, CategoryCard, Hero, type AttentionItem } from './summary';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { Modal } from '@/components/ui/modal';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Tabs } from '@/components/ui/tabs';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import { formatPrice } from '@/lib/money';
import {
  COFFEE_FORMS,
  type Facility,
  type Grade,
  type StockCarrier,
  type StockMovement,
  type StockOutRequest,
  type StockOnHand,
} from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import {
  SOURCE_LABELS,
  carrierText,
  filterMovements,
  mergeOnHand,
  gradeText,
  kgText,
  pendingRequests,
  signedKgText,
  stageTotals,
  type MovementKind,
} from '@/lib/stock';

export default function StockPage() {
  return (
    <Guard permissions={['stock.read']}>
      <Stock />
    </Guard>
  );
}

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';
const formLabel = (f: string) => COFFEE_FORMS.find((x) => x.value === f)?.label ?? f;
const when = (iso: string) => new Date(iso).toLocaleString();
const DESTINATION_TYPES = new Set(['dry_mill']);

type FormKind = 'out' | 'bag' | null;
const FORM_LABELS = {
  out: 'Ask to send out or sell coffee',
  bag: 'Weigh dried coffee into categories',
} as const;

/**
 * The coffee a washing station holds: what is on hand by grade, what came in
 * and went out, and the counts. The storekeeper works on the phone; this is for
 * the manager who reviews, and approves a count that differs from the books by
 * more than the administrator allows.
 */
function Stock() {
  const user = useSession();
  /** The site another page linked to, shown until one is chosen here. */
  const asked = useQueryParam('site');
  const [picked, setStationId] = useState<string | null>(null);
  const stationId = picked ?? asked ?? '';
  const [tab, setTab] = useState('onhand');
  const [form, setForm] = useState<FormKind>(null);
  const [done, setDone] = useState('');
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const [range, setRange] = useState(() => lastDays(30));
  const [salesKey, setSalesKey] = useState(0); // bumped when prices change, so the sales are read again
  const [search, setSearch] = useState('');
  const [kind, setKind] = useState<MovementKind>('all');

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const stations = facilities.value.filter(
    (f) =>
      (f.type === 'washing_station' || (user.hasDryMill && f.type === 'dry_mill')) &&
      user.can('stock.read', f.id),
  );
  // '' means every station, combined; sending, bagging and sales need one station chosen.
  const station = stations.find((s) => s.id === stationId) ?? null;
  const key = station?.id ?? null;
  const scope = station ? [station.id] : stations.map((s) => s.id);
  const scopeKey = scope.join(',');
  const stationName = Object.fromEntries(stations.map((s) => [s.id, s.name]));
  const showStation = !station && stations.length > 1;
  const destinations = facilities.value.filter(
    (f) => DESTINATION_TYPES.has(f.type) && f.status === 'active' && f.id !== key,
  );

  const grades = useResource<Grade[]>(() => api.items<Grade>('/grades'), [], []);
  const carriers = useResource<StockCarrier[]>(
    () =>
      key
        ? api
            .get<{ items: StockCarrier[] }>('/stock/carriers', { facility_id: key })
            .then((r) => r.items)
        : Promise.resolve([]),
    [],
    [key],
  );
  const onHand = useResource<StockOnHand | null>(
    () =>
      scope.length === 0
        ? Promise.resolve(null)
        : Promise.all(
            scope.map((id) => api.get<StockOnHand>('/stock/on-hand', { facility_id: id })),
          ).then((all) =>
            all.length === 1 ? (all[0] ?? null) : { facility_id: '', ...mergeOnHand(all) },
          ),
    null,
    [scopeKey],
  );
  const movements = useResource<(StockMovement & { station: string })[]>(
    () =>
      Promise.all(
        scope.map((id) =>
          api
            .get<{ items: StockMovement[] }>('/stock/movements', {
              facility_id: id,
              from: range.from,
              to: range.to,
            })
            .then((r) => r.items.map((m) => ({ ...m, station: stationName[id] ?? '' }))),
        ),
      ).then((all) => all.flat().sort((a, b) => b.at.localeCompare(a.at))),
    [],
    [scopeKey, range.from, range.to],
  );
  const requests = useResource<StockOutRequest[]>(
    () =>
      Promise.all(
        scope.map((id) =>
          api
            .get<{ items: StockOutRequest[] }>('/stock/out-requests', { facility_id: id })
            .then((r) => r.items),
        ),
      ).then((all) => all.flat().sort((a, b) => b.requested_at.localeCompare(a.requested_at))),
    [],
    [scopeKey],
  );

  const canMove = station ? user.can('stock.move', station.id) : false;
  const canIn = (permission: string) => scope.some((id) => user.can(permission, id));
  const canApproveOut = canIn('stock.out.approve');
  const canSetPrice = canIn('stock.price.set');
  const canSeePrice = station ? user.can('stock.price.view', station.id) || canSetPrice : false;

  const reloadAll = () => {
    onHand.reload();
    movements.reload();
    requests.reload();
  };

  /** Sets the prices of a sale; returns the reason it failed, or null. */
  async function setPrices(
    request: StockOutRequest,
    prices: { line_no: number; price_per_kg: string }[],
    dueOn = '',
  ): Promise<string | null> {
    try {
      await api.post(`/stock/out-requests/${request.id}/prices`, {
        lines: prices,
        ...(dueOn ? { due_on: dueOn } : {}),
      });
      setDone('Prices saved. The sale now counts in the sales.');
      reloadAll();
      setSalesKey((n) => n + 1);
      return null;
    } catch (e) {
      return errorMessage(e);
    }
  }

  async function decideOut(request: StockOutRequest, decision: 'approve' | 'reject', reason = '') {
    setBusy(true);
    setFailure('');
    setDone('');
    try {
      await api.post(`/stock/out-requests/${request.id}/decision`, {
        decision,
        ...(decision === 'reject' ? { reason } : {}),
      });
      setDone(
        decision === 'approve'
          ? 'Approved. The coffee has left the books.'
          : 'Rejected. The coffee is free again and the storekeeper sees why.',
      );
      reloadAll();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  const lines = onHand.value?.lines ?? [];
  const shownMoves = filterMovements(movements.value, { search, kind });
  const waitingOut = pendingRequests(requests.value);

  const toPrice = requests.value.filter(
    (r) => r.purpose === 'sale' && r.status === 'approved' && !r.priced,
  ).length;
  const attention: AttentionItem[] = [
    ...(canApproveOut && waitingOut > 0
      ? [
          {
            key: 'approve',
            text: `${waitingOut} send-out${waitingOut === 1 ? '' : 's'} to approve`,
            action: 'Review',
            onPress: () => setTab('requests'),
          },
        ]
      : []),
    ...(canSetPrice && toPrice > 0
      ? [
          {
            key: 'price',
            text: `${toPrice} sale${toPrice === 1 ? '' : 's'} to price`,
            action: 'Set prices',
            onPress: () => setTab('requests'),
          },
        ]
      : []),
    ...(!canApproveOut && waitingOut > 0
      ? [
          {
            key: 'out',
            text: `${waitingOut} send-out${waitingOut === 1 ? '' : 's'} waiting for approval`,
            action: 'See',
            onPress: () => setTab('requests'),
          },
        ]
      : []),
  ];

  const onHandTab = (
    <Card padded={false}>
      <Table caption="Coffee on hand">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              Grade
            </th>
            <th scope="col" className={TH}>
              Coffee type
            </th>
            <th scope="col" className={`${TH} text-right`}>
              On hand
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Reserved
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Sacks
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Came in
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Sent out or sold
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Became dried coffee
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Count adjustments
            </th>
          </tr>
        </thead>
        <tbody>
          {lines.length === 0 ? (
            <tr>
              <td colSpan={9} className={`${TD} text-muted`}>
                Nothing is held yet. Coffee appears here once the receptionist weighs a load.
              </td>
            </tr>
          ) : (
            lines.map((l) => (
              <tr key={`${l.grade_id ?? 'none'}|${l.coffee_form}`}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {l.grade_name ?? 'No grade'}
                </th>
                <td className={TD}>{formLabel(l.coffee_form)}</td>
                <td className={`${TD} text-right font-semibold`}>{kgText(l.kg)}</td>
                <td className={`${TD} text-right`}>
                  {Number(l.reserved_kg) > 0 ? (
                    <span title="Waiting for a send-out to be approved">
                      {kgText(l.reserved_kg)}
                    </span>
                  ) : (
                    '—'
                  )}
                </td>
                <td className={`${TD} text-right`}>
                  {l.sacks ?? (
                    <span className="text-muted" title="Known after the first count">
                      —
                    </span>
                  )}
                </td>
                <td className={`${TD} text-right`}>{kgText(l.in_kg)}</td>
                <td className={`${TD} text-right`}>{kgText(l.out_kg)}</td>
                <td className={`${TD} text-right`}>
                  {Number(l.used_kg) > 0 ? kgText(l.used_kg) : '—'}
                </td>
                <td className={`${TD} text-right`}>{signedKgText(l.adjusted_kg)}</td>
              </tr>
            ))
          )}
        </tbody>
        {lines.length > 0 ? (
          <tfoot>
            <tr className="bg-brand-soft/40">
              <th scope="row" colSpan={3} className={`${TD} font-bold text-ink`}>
                Total
              </th>
              <td className={`${TD} text-right font-bold text-ink`}>
                {kgText(onHand.value?.total_kg ?? '0')}
              </td>
              <td colSpan={5} className={`${TD} text-xs text-muted`}>
                Sacks are known once the coffee is bagged or counted.
              </td>
            </tr>
          </tfoot>
        ) : null}
      </Table>
    </Card>
  );

  const movementsTab = (
    <div className="flex flex-col gap-4">
      <Card>
        <div className="flex flex-wrap items-end gap-3">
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
          <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
            Search
            <input
              type="search"
              value={search}
              placeholder="Grade, reference or person"
              autoComplete="off"
              className={FILTER_CLASS}
              onChange={(e) => setSearch(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            Show
            <select
              value={kind}
              className={FILTER_CLASS}
              onChange={(e) => setKind(e.target.value as MovementKind)}
            >
              <option value="all">Everything</option>
              <option value="in">Coming in</option>
              <option value="out">Going out</option>
              <option value="convert">Bagging</option>
              <option value="adjust">Count adjustments</option>
            </select>
          </label>
          {search.trim() !== '' || kind !== 'all' ? (
            <>
              <p className="self-center text-sm text-muted" role="status">
                Showing {shownMoves.length} of {movements.value.length}
              </p>
              <Button
                size="sm"
                variant="ghost"
                onPress={() => {
                  setSearch('');
                  setKind('all');
                }}
              >
                Clear filters
              </Button>
            </>
          ) : null}
        </div>
      </Card>
      <Card padded={false}>
        <Table caption="Stock movements">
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
                What
              </th>
              <th scope="col" className={TH}>
                Coffee
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Kilos
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Sacks
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Price per kg
              </th>
              <th scope="col" className={TH}>
                From / to
              </th>
              <th scope="col" className={TH}>
                Carried by
              </th>
              <th scope="col" className={TH}>
                Reference
              </th>
              <th scope="col" className={TH}>
                By
              </th>
            </tr>
          </thead>
          <tbody>
            {shownMoves.length === 0 ? (
              <tr>
                <td colSpan={showStation ? 11 : 10} className={`${TD} text-muted`}>
                  {movements.value.length === 0
                    ? 'Nothing moved in these dates.'
                    : 'No movement matches these filters.'}
                </td>
              </tr>
            ) : (
              shownMoves.map((m) => (
                <tr key={`${m.source}-${m.id}-${m.grade_id ?? ''}-${m.coffee_form}`}>
                  <td className={TD}>{when(m.at)}</td>
                  {showStation ? <td className={TD}>{m.station}</td> : null}
                  <td className={TD}>
                    <Tag
                      kind={
                        m.source === 'sale'
                          ? 'ok'
                          : m.kind === 'out'
                            ? 'warn'
                            : m.kind === 'adjust' || m.kind === 'convert'
                              ? 'info'
                              : 'ok'
                      }
                    >
                      {SOURCE_LABELS[m.source]}
                    </Tag>
                  </td>
                  <td className={TD}>{gradeText(m.grade_name, formLabel(m.coffee_form))}</td>
                  <td className={`${TD} text-right font-semibold`}>{signedKgText(m.kg)}</td>
                  <td className={`${TD} text-right`}>
                    {m.sacks === 0 ? '—' : m.sacks > 0 ? `+${m.sacks}` : `−${Math.abs(m.sacks)}`}
                  </td>
                  <td className={`${TD} text-right`}>
                    {m.price_per_kg
                      ? `${formatPrice(m.price_per_kg, m.currency ?? 'RWF')} ${m.currency ?? ''}`
                      : '—'}
                  </td>
                  <td className={TD}>{m.counterparty ?? '—'}</td>
                  <td className={TD}>
                    {carrierText(m)}
                    {m.carrier_phone ? (
                      <span className="block text-xs text-muted">{m.carrier_phone}</span>
                    ) : null}
                  </td>
                  <td className={`${TD} font-mono`}>{m.reference ?? '—'}</td>
                  <td className={TD}>{m.by ?? '—'}</td>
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
        title="Stock"
        subtitle="What a washing station holds, from cherry to dried coffee in its categories, and what is waiting to go out."
      />

      {facilities.isLoading ? (
        <Loading label="Loading…" />
      ) : facilities.error ? (
        <Banner kind="danger">{errorMessage(facilities.error)}</Banner>
      ) : stations.length === 0 ? (
        <Empty title="No washing station" hint="You hold no stock access at a washing station." />
      ) : (
        <div className="flex flex-col gap-5">
          <div className="flex flex-wrap items-center gap-3">
            {stations.length > 1 ? (
              <label className="flex items-center gap-2 text-sm font-semibold text-ink">
                Station
                <select
                  value={station?.id ?? ''}
                  className={FILTER_CLASS}
                  onChange={(e) => {
                    setStationId(e.target.value);
                    setForm(null);
                  }}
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
              <span className="text-lg font-bold text-ink">{stations[0]?.name}</span>
            )}
            <div className="ml-auto flex flex-wrap gap-2">
              {canMove ? (
                <Button
                  size="sm"
                  variant="secondary"
                  onPress={() => {
                    setDone('');
                    setForm('out');
                  }}
                >
                  {station?.type === 'dry_mill' ? 'Sell coffee' : 'Ask to send out or sell'}
                </Button>
              ) : null}
              {canMove && station?.type !== 'dry_mill' ? (
                <Button
                  size="sm"
                  onPress={() => {
                    setDone('');
                    setForm('bag');
                  }}
                >
                  Weigh into categories
                </Button>
              ) : null}
            </div>
          </div>

          <div className="grid gap-4 lg:grid-cols-3">
            <div className="lg:col-span-2">
              <Hero
                lines={lines}
                totalKg={onHand.value?.total_kg ?? '0'}
                sacks={{
                  n: stageTotals(lines).driedSacks,
                  known: stageTotals(lines).driedSacksKnown,
                }}
              />
            </div>
            <AttentionCard items={attention} />
          </div>
          <CategoryCard lines={lines} />

          {done ? <Banner kind="ok">{done}</Banner> : null}
          {failure ? <Banner kind="danger">{failure}</Banner> : null}

          {form && station ? (
            <Modal
              label={
                form === 'out' && station.type === 'dry_mill' ? 'Sell coffee' : FORM_LABELS[form]
              }
              onClose={() => setForm(null)}
            >
              {form === 'out' ? (
                <MoveForm
                  key={form}
                  mode="out"
                  facilityId={station.id}
                  destinations={destinations}
                  grades={grades.value}
                  carriers={carriers.value}
                  sellFrom={station.type === 'dry_mill' ? (onHand.value?.lines ?? []) : undefined}
                  onClose={() => setForm(null)}
                  onDone={(message) => {
                    setForm(null);
                    setDone(message);
                    reloadAll();
                  }}
                />
              ) : null}
              {form === 'bag' ? (
                <BagForm
                  facilityId={station.id}
                  grades={grades.value}
                  onClose={() => setForm(null)}
                  onDone={(message) => {
                    setForm(null);
                    setDone(message);
                    reloadAll();
                  }}
                />
              ) : null}
            </Modal>
          ) : null}
          {onHand.error ? <Banner kind="danger">{errorMessage(onHand.error)}</Banner> : null}
          <Tabs
            label="Stock"
            value={tab}
            onChange={setTab}
            items={[
              { id: 'onhand', label: 'All stock', count: lines.length, content: onHandTab },
              {
                id: 'requests',
                label: 'Send-outs',
                count: waitingOut,
                content: (
                  <RequestsTab
                    requests={requests.value}
                    stationNames={showStation ? stationName : undefined}
                    canApprove={canApproveOut}
                    canSetPrice={canSetPrice}
                    userId={user.user?.id ?? null}
                    busy={busy}
                    onDecide={(r, d, reason) => void decideOut(r, d, reason)}
                    onSetPrices={setPrices}
                  />
                ),
              },
              { id: 'movements', label: 'Movements', content: movementsTab },
              ...(station && canSeePrice
                ? [
                    {
                      id: 'sales',
                      label: 'Sales',
                      content: <SalesTab key={salesKey} facilityId={station.id} />,
                    },
                  ]
                : []),
            ]}
          />
        </div>
      )}
    </>
  );
}
