'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { BarList, Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Table, TD, TH } from '@/components/ui/table';
import { api } from '@/lib/api';
import { farmerStats, kgByGrade, kgByMonth } from '@/lib/farmer-stats';
import {
  FARMER_STATUSES,
  GENDERS,
  MEMBERSHIP_STATUSES,
  labelFor,
  type Delivery,
  type Facility,
  type FarmerDetail,
  type FarmerOwed,
} from '@/lib/models';
import { formatAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function FarmerProfilePage() {
  return (
    <Guard permissions={['farmer.read']}>
      <FarmerProfile />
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

/** One farmer: who they are, their plots, and what they have delivered and are owed. */
function FarmerProfile() {
  const session = useSession();
  const id = useQueryParam('id');

  const farmer = useResource<FarmerDetail | null>(
    () => (id ? api.get<FarmerDetail>(`/farmers/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );
  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  // Deliveries and what is owed are separate permissions from reading the farmer, so each
  // loads on its own and a refusal only empties its own part of the page.
  const deliveries = useResource<Delivery[]>(
    () => (id ? api.all<Delivery>('/deliveries', { farmer_id: id }) : Promise.resolve([])),
    [],
    [id],
  );
  const canSeeOwed = session.canAny('payment.create', 'payment.approve', 'payment.execute');
  const owed = useResource<FarmerOwed | null>(
    () =>
      id && farmer.value && canSeeOwed
        ? api
            .items<FarmerOwed>('/farmer-payments/owed', { search: farmer.value.farmer_number })
            .then((l) => l.find((o) => o.farmer_id === id) ?? null)
        : Promise.resolve(null),
    null,
    [id, farmer.value?.farmer_number, canSeeOwed],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Farmer" />
        <Banner kind="warn">No farmer was chosen.</Banner>
        <LinkButton href="/farmers" variant="secondary">
          Back to farmers
        </LinkButton>
      </>
    );
  }
  if (farmer.error) return <Banner kind="danger">{errorMessage(farmer.error)}</Banner>;
  const f = farmer.value;
  if (!f) return <Loading label="Loading farmer…" />;

  const site = sites.value.find((s) => s.id === f.home_facility_id)?.name;
  const place = [f.village, f.cell, f.sector, f.district].filter(Boolean).join(', ');
  const stats = farmerStats(deliveries.value);
  const money = (c: number) => `${formatAmount(c, 'RWF')} RWF`;
  const owedCents = owed.value ? Math.round(Number(owed.value.owed) * 100) : null;

  return (
    <>
      <PageHeader title={f.full_name} subtitle={`${f.farmer_number} · ${site ?? 'Unknown site'}`}>
        {session.can('farmer.update') && f.status !== 'merged' ? (
          <LinkButton href={`/farmers/edit?id=${f.id}`} variant="secondary">
            Edit
          </LinkButton>
        ) : null}
        <LinkButton href="/farmers" variant="ghost">
          All farmers
        </LinkButton>
      </PageHeader>

      <div className="flex flex-col gap-5">
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiTile
            label="Deliveries"
            value={stats.deliveries}
            hint={`Last: ${day(stats.lastAt)}`}
          />
          <KpiTile label="Coffee delivered" value={kg(stats.kg)} />
          <KpiTile
            label="Value of coffee"
            value={money(stats.cents)}
            hint={
              stats.avgPerKgCents === null
                ? undefined
                : `${formatAmount(stats.avgPerKgCents, 'RWF')} RWF per kg on average`
            }
          />
          <KpiTile
            label="Owed to this farmer"
            value={owedCents === null ? '—' : money(owedCents)}
            hint={canSeeOwed ? undefined : 'Needs a payment permission'}
            tone={owedCents ? 'warn' : 'ink'}
          />
        </div>

        {deliveries.error ? (
          <Banner kind="warn">
            Deliveries are not available: {errorMessage(deliveries.error)}
          </Banner>
        ) : deliveries.isLoading ? (
          <Loading label="Loading deliveries…" />
        ) : (
          <div className="grid gap-5 lg:grid-cols-2">
            <Card heading="Coffee delivered, last 12 months">
              <Columns
                label="Kilos delivered per month"
                rows={kgByMonth(deliveries.value)}
                format={kg}
              />
            </Card>
            <Card heading="By grade">
              {kgByGrade(deliveries.value).length === 0 ? (
                <Empty title="No coffee delivered yet" />
              ) : (
                <BarList label="Kilos by grade" rows={kgByGrade(deliveries.value)} format={kg} />
              )}
            </Card>
          </div>
        )}

        <div className="grid gap-5 lg:grid-cols-2">
          <Card heading="Profile">
            <dl className="grid gap-3 sm:grid-cols-2">
              <Fact label="Status" value={labelFor(FARMER_STATUSES, f.status)} />
              <Fact label="Membership" value={labelFor(MEMBERSHIP_STATUSES, f.membership_status)} />
              <Fact label="Phone" value={f.phone} />
              <Fact label="National ID" value={f.national_id_masked} />
              <Fact label="Gender" value={labelFor(GENDERS, f.gender)} />
              <Fact label="Year of birth" value={f.year_of_birth?.toString()} />
              <Fact label="Lives in" value={place} />
              <Fact label="Joined" value={f.membership_date} />
              <Fact
                label="Paid by"
                value={[f.payout_method.replace('_', ' '), f.payout_account]
                  .filter(Boolean)
                  .join(' · ')}
              />
              <Fact label="Registered" value={day(f.created_at)} />
            </dl>
          </Card>

          <Card heading={`Plots (${f.farms.length})`}>
            {f.farms.length === 0 ? (
              <Empty title="No plots recorded" />
            ) : (
              <ul className="flex flex-col gap-2">
                {f.farms.map((p) => (
                  <li
                    key={p.id}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-field border border-line px-3 py-2 text-sm"
                  >
                    <span>
                      <span className="font-semibold text-ink">{p.name}</span>
                      <span className="block text-muted">
                        {[
                          p.area_hectares ? `${p.area_hectares} ha` : null,
                          p.tree_count ? `${p.tree_count} trees` : null,
                          p.varieties.join(', ') || null,
                        ]
                          .filter(Boolean)
                          .join(' · ') || 'No details'}
                      </span>
                    </span>
                    <Tag kind={p.eudr_status === 'ok' ? 'ok' : 'warn'}>
                      {p.eudr_status === 'ok'
                        ? 'EUDR ready'
                        : p.eudr_status === 'location_required'
                          ? 'Needs GPS'
                          : 'Needs boundary'}
                    </Tag>
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </div>

        <Card heading="Recent deliveries" padded={false}>
          {deliveries.value.length === 0 ? (
            <div className="p-5">
              <Empty title="No deliveries" />
            </div>
          ) : (
            <Table caption="This farmer's most recent deliveries">
              <thead>
                <tr>
                  <th className={TH}>Date</th>
                  <th className={TH}>Receipt</th>
                  <th className={`${TH} text-right`}>Kilos</th>
                  <th className={`${TH} text-right`}>Amount</th>
                  <th className={TH}>Status</th>
                </tr>
              </thead>
              <tbody>
                {deliveries.value.slice(0, 15).map((d) => (
                  <tr key={d.id}>
                    <td className={TD}>{day(d.device_recorded_at ?? d.server_received_at)}</td>
                    <td className={`${TD} font-mono text-xs text-muted`}>{d.receipt_number}</td>
                    <td className={`${TD} text-right`}>{kg(Number(d.total_net_kg ?? 0))}</td>
                    <td className={`${TD} text-right`}>
                      {formatAmount(
                        Math.round(Number(d.total_amount ?? 0) * 100),
                        d.currency ?? 'RWF',
                      )}{' '}
                      {d.currency ?? 'RWF'}
                    </td>
                    <td className={TD}>
                      <Tag
                        kind={
                          d.status === 'verified' ? 'ok' : d.status === 'recorded' ? 'info' : 'warn'
                        }
                      >
                        {d.status?.replace('_', ' ')}
                      </Tag>
                    </td>
                  </tr>
                ))}
              </tbody>
            </Table>
          )}
        </Card>
      </div>
    </>
  );
}
