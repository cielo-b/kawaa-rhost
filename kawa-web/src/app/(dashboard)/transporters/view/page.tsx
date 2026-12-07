'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { BarList, Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  VEHICLE_TYPES,
  labelFor,
  type Dispatch,
  type Facility,
  type Session,
  type Transporter,
  type TransporterFees,
  type Trip,
} from '@/lib/models';
import { formatAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { currentSeason } from '@/lib/seasons';
import { useSession } from '@/lib/session';
import { kgByRoute, loadKgByWeek, loadStats, tripStats } from '@/lib/transporter-stats';

export default function TransporterProfilePage() {
  return (
    <Guard permissions={['transporter.read']}>
      <TransporterProfile />
    </Guard>
  );
}

const kg = (v: number) => `${Math.round(v).toLocaleString('en')} kg`;
const day = (iso: string | null | undefined) => (iso ? iso.slice(0, 10) : '—');

function Fact({ label, value }: { label: string; value: string | null | undefined }) {
  return (
    <div>
      <dt className="text-sm font-semibold text-muted">{label}</dt>
      <dd className="text-ink">{value || '—'}</dd>
    </div>
  );
}

/**
 * One transporter: who they are, what they carried, and what they have earned.
 * The API lists loads by site, so theirs are the ones sent from the sites they
 * have been assigned to that name them. Fees are per season and per site, and
 * only for those who may read them.
 */
function TransporterProfile() {
  const session = useSession();
  const id = useQueryParam('id');
  const [chosenSeason, setChosenSeason] = useState<string | null>(null);

  const transporter = useResource<Transporter | null>(
    () => (id ? api.get<Transporter>(`/transporters/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );
  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);

  const t = transporter.value;
  const siteIds = [...new Set((t?.assignments ?? []).map((x) => x.facility_id))];
  const season =
    seasons.value.find((s) => s.id === chosenSeason) ?? currentSeason(seasons.value) ?? null;

  const loads = useResource<Dispatch[]>(
    () =>
      t
        ? Promise.all(
            siteIds.map((fid) => api.all<Dispatch>('/dispatches', { from_facility_id: fid })),
          ).then((all) => all.flat().filter((d) => d.transporter_id === t.id))
        : Promise.resolve([]),
    [],
    [t?.id, siteIds.join(',')],
  );
  const trips = useResource<Trip[]>(
    () => (t ? api.all<Trip>('/transport-trips', { transporter_id: t.id }) : Promise.resolve([])),
    [],
    [t?.id],
  );

  // Fees are per site: the first site this transporter works at now, as the API itself defaults.
  const feeSite =
    (t?.assignments ?? []).find((x) => !x.ended_at)?.facility_id ?? siteIds[0] ?? null;
  const fees = useResource<TransporterFees | null>(
    () =>
      t && season && feeSite && session.can('transport.pay', feeSite)
        ? api.get<TransporterFees>(`/transporters/${t.id}/fees`, {
            facility_id: feeSite,
            session_id: season.id,
          })
        : Promise.resolve(null),
    null,
    [t?.id, season?.id, feeSite],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Transporter" />
        <Banner kind="warn">No transporter was chosen.</Banner>
        <LinkButton href="/transporters" variant="ghost">
          Back to transporters
        </LinkButton>
      </>
    );
  }
  if (transporter.error) return <Banner kind="danger">{errorMessage(transporter.error)}</Banner>;
  if (!t) return <Loading label="Loading transporter…" />;

  const stats = loadStats(loads.value);
  const trip = tripStats(trips.value);
  const f = fees.value;
  const currency = f?.currency ?? season?.currency ?? 'RWF';
  const cash = (v: string | undefined) =>
    `${formatAmount(Math.round(Number(v ?? 0) * 100), currency)} ${currency}`;
  const siteName = Object.fromEntries(sites.value.map((x) => [x.id, x.name]));
  const current = t.assignments.filter((x) => !x.ended_at);

  return (
    <>
      <PageHeader title={t.name} subtitle={`${t.transporter_code} · ${t.phone ?? 'no phone'}`}>
        <LinkButton href="/transporters" variant="ghost">
          All transporters
        </LinkButton>
      </PageHeader>

      <div className="flex flex-col gap-5">
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted">
          <Tag kind={t.status === 'active' ? 'ok' : 'warn'}>{t.status}</Tag>
          <span>
            {labelFor(VEHICLE_TYPES, t.vehicle_type)}
            {t.plate_number ? ` · ${t.plate_number}` : ''}
          </span>
        </div>

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiTile
            label="Loads carried"
            value={stats.loads}
            hint={`${stats.inTransit} on the way`}
          />
          <KpiTile label="Coffee sent" value={kg(stats.sentKg)} />
          <KpiTile
            label="Arrived"
            value={stats.arrivedPercent === null ? '—' : `${stats.arrivedPercent}%`}
            hint={`${kg(stats.receivedKg)} weighed at the station`}
            tone={stats.flagged > 0 ? 'warn' : 'ink'}
          />
          <KpiTile
            label="Loads flagged"
            value={stats.flagged}
            hint="Lost more than allowed"
            tone={stats.flagged > 0 ? 'danger' : 'ink'}
          />
        </div>

        {loads.error ? (
          <Banner kind="warn">Loads are not available: {errorMessage(loads.error)}</Banner>
        ) : loads.isLoading ? (
          <Loading label="Adding up their loads…" />
        ) : loads.value.length === 0 ? (
          <Empty title="No loads carried yet" />
        ) : (
          <div className="grid gap-5 lg:grid-cols-3">
            <div className="lg:col-span-2">
              <Card heading="Coffee sent per week">
                <Columns label="Kilos sent per week" rows={loadKgByWeek(loads.value)} format={kg} />
                <p className="mt-2 text-xs text-muted">
                  Weeks are labelled by their Monday (month-day).
                </p>
              </Card>
            </div>
            <Card heading="By route">
              <BarList label="Kilos by route" rows={kgByRoute(loads.value)} format={kg} />
            </Card>
          </div>
        )}

        {trips.value.length > 0 ? (
          <Card heading="Farmer pickups">
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile label="Trips" value={trip.trips} hint={`${trip.handedOver} handed over`} />
              <KpiTile label="Farmers served" value={trip.farmersServed} />
              <KpiTile label="Coffee collected" value={kg(trip.kg)} />
            </div>
          </Card>
        ) : null}

        {feeSite ? (
          <Card heading="Fees this season">
            {seasons.value.length > 0 ? (
              <div className="mb-4 flex flex-wrap items-center gap-4">
                <SeasonPicker
                  seasons={seasons.value}
                  selectedId={season?.id ?? null}
                  onSelect={setChosenSeason}
                />
                <span className="text-sm text-muted">at {siteName[feeSite] ?? 'their site'}</span>
              </div>
            ) : null}
            {!session.can('transport.pay', feeSite) ? (
              <p className="text-sm text-muted">You may not see what transporters earn.</p>
            ) : fees.error ? (
              <Banner kind="warn">{errorMessage(fees.error)}</Banner>
            ) : fees.isLoading ? (
              <Loading />
            ) : !f ? (
              <Empty title="No fees in this season" />
            ) : (
              <>
                <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
                  <KpiTile
                    label="Earned"
                    value={cash(f.fee_total)}
                    hint={`${f.trips} ${f.trips === 1 ? 'trip' : 'trips'} · ${kg(Number(f.delivered_kg))}`}
                  />
                  <KpiTile label="Paid" value={cash(f.paid)} tone="ok" />
                  <KpiTile
                    label="Still owed"
                    value={cash(f.balance)}
                    tone={Number(f.balance) > 0 ? 'warn' : 'ink'}
                  />
                  <KpiTile
                    label="Trips with no rate"
                    value={f.trips_without_rate}
                    tone={f.trips_without_rate > 0 ? 'warn' : 'ink'}
                    hint="No approved rate to price them"
                  />
                </div>
                {f.payments.length > 0 ? (
                  <div className="mt-4">
                    <Table caption="Payments to this transporter">
                      <thead>
                        <tr>
                          <th className={TH}>Paid</th>
                          <th className={`${TH} text-right`}>Amount</th>
                          <th className={TH}>From</th>
                          <th className={TH}>Note</th>
                        </tr>
                      </thead>
                      <tbody>
                        {f.payments.map((p) => (
                          <tr key={p.id}>
                            <td className={TD}>{day(p.paid_at)}</td>
                            <td className={`${TD} text-right`}>{cash(p.amount)}</td>
                            <td className={TD}>
                              {p.cash_source === 'cooperative_float'
                                ? 'Cooperative cash'
                                : "Agent's own money"}
                            </td>
                            <td className={`${TD} text-muted`}>{p.note ?? '—'}</td>
                          </tr>
                        ))}
                      </tbody>
                    </Table>
                  </div>
                ) : null}
              </>
            )}
          </Card>
        ) : null}

        <div className="grid gap-5 lg:grid-cols-2">
          <Card heading="Profile">
            <dl className="grid gap-3 sm:grid-cols-2">
              <Fact label="Kind" value={t.kind === 'company' ? 'Company' : 'Individual'} />
              <Fact label="Contact person" value={t.contact_person} />
              <Fact label="Phone" value={t.phone} />
              <Fact label="National ID" value={t.national_id_masked} />
              <Fact label="Vehicle" value={labelFor(VEHICLE_TYPES, t.vehicle_type)} />
              <Fact label="Plate" value={t.plate_number} />
              <Fact
                label="Paid by"
                value={[t.payout_method.replace('_', ' '), t.payout_account]
                  .filter(Boolean)
                  .join(' · ')}
              />
              <Fact label="Own login" value={t.has_login ? 'Yes' : 'An agent records for them'} />
            </dl>
            {t.notes ? <p className="mt-3 text-sm text-ink">{t.notes}</p> : null}
          </Card>
          <Card heading={`Sites (${current.length} now)`}>
            {t.assignments.length === 0 ? (
              <Empty title="Not assigned to any site" />
            ) : (
              <ul className="flex flex-col gap-1.5 text-sm">
                {t.assignments.map((x) => (
                  <li key={x.id} className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-semibold text-ink">{x.facility_name}</span>
                    <span className="text-muted">
                      {day(x.started_at)} → {x.ended_at ? day(x.ended_at) : 'now'}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </div>
      </div>
    </>
  );
}
