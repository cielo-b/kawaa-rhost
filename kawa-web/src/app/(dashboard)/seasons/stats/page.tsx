'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { BarList, Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { SESSION_STATUSES, labelFor, type Delivery, type Session } from '@/lib/models';
import { formatAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { seasonDates, seasonTone } from '@/lib/seasons';
import { kgBySite, kgByGradeSeason, kgByWeek, seasonStats, topFarmers } from '@/lib/season-stats';

/** The same permissions the API accepts on GET /sessions/{id}. */
const READ = [
  'pricing.view',
  'session.create',
  'session.open',
  'session.close',
  'collection.create',
];

export default function SeasonStatsPage() {
  return (
    <Guard permissions={READ}>
      <SeasonStats />
    </Guard>
  );
}

const kg = (v: number) => `${Math.round(v).toLocaleString('en')} kg`;

/** One season at a glance: how much was bought, from whom, where, at what grade and for how much. */
function SeasonStats() {
  const id = useQueryParam('id');
  const season = useResource<Session | null>(
    () => (id ? api.get<Session>(`/sessions/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );
  const deliveries = useResource<Delivery[]>(
    () => (id ? api.all<Delivery>('/deliveries', { session_id: id }) : Promise.resolve([])),
    [],
    [id],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Season statistics" />
        <Banner kind="warn">No season was chosen.</Banner>
        <LinkButton href="/seasons" variant="ghost">
          Back to seasons
        </LinkButton>
      </>
    );
  }
  if (season.error) return <Banner kind="danger">{errorMessage(season.error)}</Banner>;
  const s = season.value;
  if (!s) return <Loading label="Loading season…" />;

  const list = deliveries.value;
  const stats = seasonStats(list);
  const currency = s.currency;
  const money = (c: number) => `${formatAmount(c, currency)} ${currency}`;
  const names = Object.fromEntries(s.sites.map((x) => [x.facility_id, x.facility_name]));

  return (
    <>
      <PageHeader title={`${s.name} statistics`} subtitle={`${s.code} · ${seasonDates(s)}`}>
        <LinkButton href={`/seasons/detail?id=${s.id}`} variant="secondary">
          Manage season
        </LinkButton>
        <LinkButton href="/seasons" variant="ghost">
          All seasons
        </LinkButton>
      </PageHeader>

      <div className="flex flex-col gap-5">
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted">
          <Tag kind={seasonTone(s.status)}>{labelFor(SESSION_STATUSES, s.status)}</Tag>
          <span>
            {s.sites.filter((x) => x.status === 'open').length} of {s.sites.length} sites buying
          </span>
        </div>

        {deliveries.error ? (
          <Banner kind="warn">
            Deliveries are not available: {errorMessage(deliveries.error)}
          </Banner>
        ) : deliveries.isLoading ? (
          <Loading label="Adding up the season…" />
        ) : list.length === 0 ? (
          <Empty title="Nothing bought yet" hint="Figures appear once coffee is delivered." />
        ) : (
          <>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile
                label="Coffee bought"
                value={kg(stats.kg)}
                hint={`${stats.deliveries} deliveries`}
              />
              <KpiTile
                label="Value"
                value={money(stats.cents)}
                hint={
                  stats.avgPerKgCents === null
                    ? undefined
                    : `${formatAmount(stats.avgPerKgCents, currency)} ${currency} per kg on average`
                }
              />
              <KpiTile label="Farmers delivering" value={stats.farmers} />
              <KpiTile
                label="Needing review"
                value={stats.needsReview}
                tone={stats.needsReview > 0 ? 'warn' : 'ink'}
                hint="Late or flagged deliveries"
              />
            </div>

            <Card heading="Coffee bought per week">
              <Columns label="Kilos bought per week" rows={kgByWeek(list)} format={kg} />
              <p className="mt-2 text-xs text-muted">
                Weeks are labelled by their Monday (month-day).
              </p>
            </Card>

            <div className="grid gap-5 lg:grid-cols-3">
              <Card heading="By site">
                <BarList label="Kilos by site" rows={kgBySite(list, names)} format={kg} />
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
      </div>
    </>
  );
}
