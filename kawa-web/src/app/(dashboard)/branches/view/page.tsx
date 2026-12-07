'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { BarList, Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { stockByGrade } from '@/lib/dashboard';
import type { Branch, Delivery, Facility, Session, StockOnHand } from '@/lib/models';
import { formatAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import {
  kgByGradeSeason,
  kgBySeason,
  kgBySite,
  kgByWeek,
  seasonStats,
  topFarmers,
} from '@/lib/season-stats';
import { useSession } from '@/lib/session';

import { EditBranchModal } from '../edit-branch-modal';

export default function BranchProfilePage() {
  return (
    <Guard permissions={['facility.read']}>
      <BranchProfile />
    </Guard>
  );
}

const kg = (v: number) => `${Math.round(v).toLocaleString('en')} kg`;

/**
 * One branch's coffee: what its sites bought, which sites bought most, and what
 * its washing stations hold. The API lists deliveries per site, so the branch
 * is the sum of its sites'; a site the user may not read simply adds nothing.
 */
function BranchProfile() {
  const session = useSession();
  const id = useQueryParam('id');
  const [editing, setEditing] = useState(false);

  const branches = useResource<Branch[]>(() => api.items<Branch>('/branches'), [], []);
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);

  const branch = branches.value.find((b) => b.id === id) ?? null;
  const places = facilities.value.filter((f) => f.branch_id === id);
  const buyingIds = places.filter((f) => f.type === 'collection_site').map((f) => f.id);
  const stationIds = places
    .filter((f) => f.type === 'washing_station' && session.can('stock.read', f.id))
    .map((f) => f.id);
  const ready = !facilities.isLoading;

  const deliveries = useResource<Delivery[]>(
    () =>
      Promise.all(
        buyingIds.map((fid) => api.all<Delivery>('/deliveries', { facility_id: fid })),
      ).then((all) => all.flat()),
    [],
    [buyingIds.join(','), ready],
  );
  const stock = useResource<StockOnHand[]>(
    () =>
      Promise.all(
        stationIds.map((fid) => api.get<StockOnHand>('/stock/on-hand', { facility_id: fid })),
      ),
    [],
    [stationIds.join(','), ready],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Branch" />
        <Banner kind="warn">No branch was chosen.</Banner>
        <LinkButton href="/branches" variant="ghost">
          Back to washing stations
        </LinkButton>
      </>
    );
  }
  if (branches.error) return <Banner kind="danger">{errorMessage(branches.error)}</Banner>;
  if (branches.isLoading || facilities.isLoading) return <Loading label="Loading branch…" />;
  if (!branch) return <Banner kind="warn">This branch was not found.</Banner>;

  const list = deliveries.value;
  const stats = seasonStats(list);
  const currency = seasons.value[0]?.currency ?? 'RWF';
  const money = (c: number) => `${formatAmount(c, currency)} ${currency}`;
  const siteNames = Object.fromEntries(places.map((f) => [f.id, f.name]));
  const seasonNames = Object.fromEntries(seasons.value.map((s) => [s.id, s.name]));
  const held = stock.value.reduce((t, s) => t + Number(s.total_kg), 0);
  const where = [branch.district, branch.sector, branch.cell].filter(Boolean).join(' / ');

  return (
    <>
      <PageHeader title={branch.name} subtitle={[branch.code, where].filter(Boolean).join(' · ')}>
        {session.can('facility.manage') ? (
          <Button variant="secondary" onPress={() => setEditing(true)}>
            Edit branch
          </Button>
        ) : null}
        <LinkButton href="/branches" variant="ghost">
          All washing stations
        </LinkButton>
      </PageHeader>

      {editing ? (
        <EditBranchModal
          branch={branch}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            branches.reload();
          }}
        />
      ) : null}

      <div className="flex flex-col gap-5">
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted">
          <Tag kind={branch.status === 'active' ? 'ok' : 'warn'}>{branch.status}</Tag>
          <span>
            {buyingIds.length} {buyingIds.length === 1 ? 'collection site' : 'collection sites'} ·{' '}
            {places.length} {places.length === 1 ? 'place' : 'places'} in all
          </span>
        </div>

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiTile
            label="Coffee bought"
            value={kg(stats.kg)}
            hint={`${stats.deliveries} deliveries`}
          />
          <KpiTile label="Value" value={money(stats.cents)} />
          <KpiTile label="Farmers delivering" value={stats.farmers} />
          <KpiTile
            label="In stock now"
            value={stationIds.length === 0 ? '—' : kg(held)}
            hint={stationIds.length === 0 ? 'No station you may see stock for' : undefined}
          />
        </div>

        {buyingIds.length === 0 ? (
          <Empty
            title="No collection site in this branch"
            hint="Coffee is bought at collection sites."
          />
        ) : deliveries.error ? (
          <Banner kind="warn">
            Deliveries are not available: {errorMessage(deliveries.error)}
          </Banner>
        ) : deliveries.isLoading ? (
          <Loading label="Adding up the branch…" />
        ) : list.length === 0 ? (
          <Empty title="No coffee bought in this branch yet" />
        ) : (
          <>
            <Card heading="Coffee bought per week">
              <Columns label="Kilos bought per week" rows={kgByWeek(list)} format={kg} />
              <p className="mt-2 text-xs text-muted">
                Weeks are labelled by their Monday (month-day).
              </p>
            </Card>
            <div className="grid gap-5 lg:grid-cols-2 xl:grid-cols-4">
              <Card heading="By site">
                <BarList label="Kilos by site" rows={kgBySite(list, siteNames)} format={kg} />
              </Card>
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

        {stockByGrade(stock.value).length > 0 ? (
          <Card heading="Coffee in stock at this branch's stations">
            <BarList label="Kilos in stock by grade" rows={stockByGrade(stock.value)} format={kg} />
          </Card>
        ) : null}
      </div>
    </>
  );
}
