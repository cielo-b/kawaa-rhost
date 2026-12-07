'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { BarList, Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { stockByGrade } from '@/lib/dashboard';
import {
  FACILITY_TYPES,
  labelFor,
  type Agent,
  type Branch,
  type Delivery,
  type Facility,
  type Farmer,
  type Session,
  type StockOnHand,
} from '@/lib/models';
import { formatAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { siteHome } from '@/lib/site-form';
import { kgByGradeSeason, kgBySeason, kgByWeek, seasonStats, topFarmers } from '@/lib/season-stats';

export default function SiteProfilePage() {
  return (
    <Guard permissions={['facility.read']}>
      <SiteProfile />
    </Guard>
  );
}

const kg = (v: number) => `${Math.round(v).toLocaleString('en')} kg`;

function Fact({ label, value }: { label: string; value: string | null | undefined }) {
  return (
    <div>
      <dt className="text-sm font-semibold text-muted">{label}</dt>
      <dd className="text-ink">{value || '—'}</dd>
    </div>
  );
}

/**
 * One site: where it is, who works and sells to it, and what has gone through it.
 * Each part loads on its own and only for a user who may see it, so a role with
 * fewer permissions simply gets a shorter page.
 */
function SiteProfile() {
  const session = useSession();
  const id = useQueryParam('id');

  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const branches = useResource<Branch[]>(() => api.items<Branch>('/branches'), [], []);
  const site = sites.value.find((f) => f.id === id) ?? null;

  const canFarmers = session.can('farmer.read', id);
  const canAgents = session.can('agent.read');
  const canStock = session.can('stock.read', id);

  const deliveries = useResource<Delivery[]>(
    () => (id ? api.all<Delivery>('/deliveries', { facility_id: id }) : Promise.resolve([])),
    [],
    [id],
  );
  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);
  const farmers = useResource<Farmer[]>(
    () =>
      id && canFarmers ? api.all<Farmer>('/farmers', { facility_id: id }) : Promise.resolve([]),
    [],
    [id, canFarmers],
  );
  const agents = useResource<Agent[]>(
    () => (canAgents ? api.all<Agent>('/agents') : Promise.resolve([])),
    [],
    [canAgents],
  );
  const stock = useResource<StockOnHand | null>(
    () =>
      id && canStock && site?.type === 'washing_station'
        ? api.get<StockOnHand>('/stock/on-hand', { facility_id: id })
        : Promise.resolve(null),
    null,
    [id, canStock, site?.type],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Site" />
        <Banner kind="warn">No site was chosen.</Banner>
        <LinkButton href="/sites" variant="ghost">
          Back to sites
        </LinkButton>
      </>
    );
  }
  if (sites.error) return <Banner kind="danger">{errorMessage(sites.error)}</Banner>;
  if (sites.isLoading) return <Loading label="Loading site…" />;
  if (!site) return <Banner kind="warn">This site was not found.</Banner>;

  const list = deliveries.value;
  const stats = seasonStats(list);
  const currency = seasons.value[0]?.currency ?? 'RWF';
  const money = (c: number) => `${formatAmount(c, currency)} ${currency}`;
  const seasonNames = Object.fromEntries(seasons.value.map((s) => [s.id, s.name]));
  const staff = agents.value.filter((a) =>
    a.assignments.some((x) => x.facility_id === id && !x.ended_at && a.status === 'active'),
  );
  const branch = branches.value.find((b) => b.id === site.branch_id)?.name;

  return (
    <>
      <PageHeader
        title={site.name}
        subtitle={`${site.code} · ${labelFor(FACILITY_TYPES, site.type)}`}
      >
        {session.can('facility.manage') ? (
          <LinkButton href={`/sites/edit?id=${site.id}`} variant="secondary">
            Edit
          </LinkButton>
        ) : null}
        <LinkButton href={siteHome(site.type).href} variant="ghost">
          All {siteHome(site.type).label}
        </LinkButton>
      </PageHeader>

      <div className="flex flex-col gap-5">
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiTile
            label="Coffee bought"
            value={kg(stats.kg)}
            hint={`${stats.deliveries} deliveries`}
          />
          <KpiTile label="Value" value={money(stats.cents)} />
          <KpiTile
            label="Farmers"
            value={canFarmers ? farmers.value.length : stats.farmers}
            hint={canFarmers ? 'Registered here' : 'Delivered here'}
          />
          <KpiTile
            label="Agents"
            value={canAgents ? staff.length : '—'}
            hint={canAgents ? 'Assigned now' : 'Needs permission to see agents'}
          />
        </div>

        {deliveries.error ? (
          <Banner kind="warn">
            Deliveries are not available: {errorMessage(deliveries.error)}
          </Banner>
        ) : deliveries.isLoading ? (
          <Loading label="Adding up the site…" />
        ) : list.length === 0 ? (
          <Empty title="No coffee bought here yet" />
        ) : (
          <>
            <Card heading="Coffee bought per week">
              <Columns label="Kilos bought per week" rows={kgByWeek(list)} format={kg} />
              <p className="mt-2 text-xs text-muted">
                Weeks are labelled by their Monday (month-day).
              </p>
            </Card>
            <div className="grid gap-5 lg:grid-cols-3">
              <Card heading="By season">
                <BarList label="Kilos by season" rows={kgBySeason(list, seasonNames)} format={kg} />
              </Card>
              <Card heading="By grade">
                <BarList label="Kilos by grade" rows={kgByGradeSeason(list)} format={kg} />
              </Card>
              <Card heading="Biggest suppliers">
                <BarList label="Kilos by farmer" rows={topFarmers(list)} format={kg} />
              </Card>
            </div>
          </>
        )}

        {stock.value && stockByGrade([stock.value]).length > 0 ? (
          <Card heading="Coffee in stock here">
            <p className="mb-3 text-sm text-muted">Held now: {kg(Number(stock.value.total_kg))}</p>
            <BarList
              label="Kilos in stock by grade"
              rows={stockByGrade([stock.value])}
              format={kg}
            />
          </Card>
        ) : null}

        <div className="grid gap-5 lg:grid-cols-2">
          <Card heading="Details">
            <dl className="grid gap-3 sm:grid-cols-2">
              <Fact label="Type" value={labelFor(FACILITY_TYPES, site.type)} />
              <Fact label="Washing station" value={branch} />
              <Fact label="Area" value={site.admin_area} />
              <Fact
                label="Location"
                value={
                  site.location
                    ? `${site.location.lat.toFixed(5)}, ${site.location.lng.toFixed(5)}`
                    : null
                }
              />
              <div>
                <dt className="text-sm font-semibold text-muted">Status</dt>
                <dd>
                  <Tag kind={site.status === 'active' ? 'ok' : 'warn'}>{site.status}</Tag>
                </dd>
              </div>
            </dl>
          </Card>
          <Card heading={`Agents here (${staff.length})`}>
            {!canAgents ? (
              <p className="text-sm text-muted">You may not see agents.</p>
            ) : staff.length === 0 ? (
              <Empty title="No agent is assigned" />
            ) : (
              <ul className="flex flex-col gap-1.5 text-sm">
                {staff.map((a) => (
                  <li key={a.id} className="flex justify-between gap-3">
                    <span className="text-ink">{a.full_name}</span>
                    <span className="font-mono text-xs text-muted">{a.agent_code}</span>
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
