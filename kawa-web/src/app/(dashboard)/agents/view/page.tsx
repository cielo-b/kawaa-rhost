'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { BarList, Columns, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { settlementTone } from '@/lib/agent-money';
import {
  EMPLOYMENT_TYPES,
  SETTLEMENT_STATUSES,
  labelFor,
  type Agent,
  type AgentMoney,
  type AgentSettlement,
  type Delivery,
  type Facility,
  type Session,
} from '@/lib/models';
import { formatAmount, formatPerKg } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { currentSeason } from '@/lib/seasons';
import {
  kgByGradeSeason,
  kgBySeason,
  kgBySite,
  kgByWeek,
  seasonStats,
  topFarmers,
} from '@/lib/season-stats';
import { useSession } from '@/lib/session';
import { useState } from 'react';

import { DeliveryStations } from './delivery-stations';

export default function AgentProfilePage() {
  return (
    <Guard permissions={['agent.read']}>
      <AgentProfile />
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
 * One field agent: who they are, where they work, what they have bought, and
 * what they hold and are owed. The API lists deliveries per site, so the
 * agent's are the ones recorded by their membership at the sites they have
 * been assigned to. Money is per season and only for those who may see it.
 */
function AgentProfile() {
  const session = useSession();
  const id = useQueryParam('id');
  const [chosen, setChosen] = useState<string | null>(null);

  const agent = useResource<Agent | null>(
    () => (id ? api.get<Agent>(`/agents/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );
  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);

  const a = agent.value;
  const siteIds = [...new Set((a?.assignments ?? []).map((x) => x.facility_id))];
  const canMoney = session.canAny(
    'cash.count',
    'cash.float.issue',
    'payment.create',
    'cash.reimburse.approve',
  );
  const season = seasons.value.find((s) => s.id === chosen) ?? currentSeason(seasons.value) ?? null;

  const deliveries = useResource<Delivery[]>(
    () =>
      a
        ? Promise.all(
            siteIds.map((fid) => api.all<Delivery>('/deliveries', { facility_id: fid })),
          ).then((all) => all.flat().filter((d) => d.recorded_by_member_id === a.member_id))
        : Promise.resolve([]),
    [],
    [a?.id, siteIds.join(',')],
  );
  const money = useResource<AgentMoney | null>(
    () =>
      a && season && canMoney
        ? api
            .items<AgentMoney>('/agent-cash', { session_id: season.id })
            .then((all) => all.find((m) => m.agent_id === a.id) ?? null)
        : Promise.resolve(null),
    null,
    [a?.id, season?.id, canMoney],
  );
  const statements = useResource<AgentSettlement[]>(
    () =>
      a && canMoney
        ? api.all<AgentSettlement>('/agent-settlements', { agent_id: a.id })
        : Promise.resolve([]),
    [],
    [a?.id, canMoney],
  );

  if (!id) {
    return (
      <>
        <PageHeader title="Field agent" />
        <Banner kind="warn">No agent was chosen.</Banner>
        <LinkButton href="/agents" variant="ghost">
          Back to agents
        </LinkButton>
      </>
    );
  }
  if (agent.error) return <Banner kind="danger">{errorMessage(agent.error)}</Banner>;
  if (!a) return <Loading label="Loading agent…" />;

  const list = deliveries.value;
  const stats = seasonStats(list);
  const currency = season?.currency ?? seasons.value[0]?.currency ?? 'RWF';
  const cash = (c: number) => `${formatAmount(c, currency)} ${currency}`;
  const siteName = Object.fromEntries(sites.value.map((f) => [f.id, f.name]));
  const seasonName = Object.fromEntries(seasons.value.map((s) => [s.id, s.name]));
  const current = a.assignments.filter((x) => !x.ended_at);
  const m = money.value;
  const amount = (v: string | undefined) => Math.round(Number(v ?? 0) * 100);

  return (
    <>
      <PageHeader title={a.full_name} subtitle={`${a.agent_code} · ${a.phone ?? 'no phone'}`}>
        {session.can('agent.manage') ? (
          <LinkButton href={`/agents/edit?id=${a.id}`} variant="secondary">
            Edit
          </LinkButton>
        ) : null}
        <LinkButton href="/agents" variant="ghost">
          All agents
        </LinkButton>
      </PageHeader>

      <div className="flex flex-col gap-5">
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted">
          <Tag kind={a.status === 'active' ? 'ok' : 'warn'}>{a.status}</Tag>
          <span>
            {labelFor(EMPLOYMENT_TYPES, a.employment_type)} ·{' '}
            {formatPerKg(a.commission_per_kg, currency)} commission
          </span>
        </div>

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiTile
            label="Coffee bought"
            value={kg(stats.kg)}
            hint={`${stats.deliveries} deliveries`}
          />
          <KpiTile label="Value" value={cash(stats.cents)} />
          <KpiTile label="Farmers served" value={stats.farmers} />
          <KpiTile
            label="Sites now"
            value={current.length}
            hint={current.map((x) => x.facility_name).join(', ') || 'None'}
          />
        </div>

        {deliveries.error ? (
          <Banner kind="warn">
            Deliveries are not available: {errorMessage(deliveries.error)}
          </Banner>
        ) : deliveries.isLoading ? (
          <Loading label="Adding up what they bought…" />
        ) : list.length === 0 ? (
          <Empty title="No coffee recorded by this agent yet" />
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
                <BarList label="Kilos by site" rows={kgBySite(list, siteName)} format={kg} />
              </Card>
              <Card heading="By season">
                <BarList label="Kilos by season" rows={kgBySeason(list, seasonName)} format={kg} />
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

        {canMoney ? (
          <Card heading="Money this season">
            {seasons.value.length > 0 ? (
              <div className="mb-4">
                <SeasonPicker
                  seasons={seasons.value}
                  selectedId={season?.id ?? null}
                  onSelect={setChosen}
                />
              </div>
            ) : null}
            {money.error ? (
              <Banner kind="warn">{errorMessage(money.error)}</Banner>
            ) : money.isLoading ? (
              <Loading />
            ) : !m ? (
              <Empty title="No money recorded for this agent in this season" />
            ) : (
              <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <KpiTile
                  label="Cash held"
                  value={cash(amount(m.float_in_hand))}
                  hint={`${cash(amount(m.float_issued))} issued`}
                  tone={amount(m.float_in_hand) > 0 ? 'warn' : 'ink'}
                />
                <KpiTile label="Commission earned" value={cash(amount(m.commission_earned))} />
                <KpiTile
                  label="Owed, no statement yet"
                  value={cash(amount(m.owed_unclaimed))}
                  tone={amount(m.owed_unclaimed) > 0 ? 'warn' : 'ink'}
                />
                <KpiTile label="Paid so far" value={cash(amount(m.paid))} tone="ok" />
              </div>
            )}
          </Card>
        ) : null}

        {canMoney && statements.value.length > 0 ? (
          <Card heading="Statements" padded={false}>
            <Table caption="This agent's statements">
              <thead>
                <tr>
                  <th className={TH}>Drawn up</th>
                  <th className={TH}>Season</th>
                  <th className={`${TH} text-right`}>Total</th>
                  <th className={TH}>Status</th>
                </tr>
              </thead>
              <tbody>
                {statements.value.slice(0, 10).map((s) => (
                  <tr key={s.id}>
                    <td className={TD}>{day(s.created_at)}</td>
                    <td className={TD}>{seasonName[s.session_id] ?? '—'}</td>
                    <td className={`${TD} text-right`}>
                      {formatAmount(Math.round(Number(s.total_amount) * 100), s.currency)}{' '}
                      {s.currency}
                    </td>
                    <td className={TD}>
                      <Tag kind={settlementTone(s.status)}>
                        {labelFor(SETTLEMENT_STATUSES, s.status)}
                      </Tag>
                    </td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </Card>
        ) : null}

        <div className="grid gap-5 lg:grid-cols-2">
          <Card heading="Profile">
            <dl className="grid gap-3 sm:grid-cols-2">
              <Fact label="Phone" value={a.phone} />
              <Fact label="Email" value={a.email} />
              <Fact label="Employment" value={labelFor(EMPLOYMENT_TYPES, a.employment_type)} />
              <Fact label="Commission" value={formatPerKg(a.commission_per_kg, currency)} />
              <Fact
                label="Paid by"
                value={[a.payout_method.replace('_', ' '), a.payout_account]
                  .filter(Boolean)
                  .join(' · ')}
              />
              <Fact label="Registered" value={day(a.created_at)} />
            </dl>
            {a.notes ? <p className="mt-3 text-sm text-ink">{a.notes}</p> : null}
          </Card>
          <DeliveryStations
            agent={a}
            facilities={sites.value}
            canEdit={session.can('agent.manage') && a.status === 'active'}
            onSaved={agent.reload}
          />
          <Card heading="Site assignments">
            {a.assignments.length === 0 ? (
              <Empty title="Not assigned to any site" />
            ) : (
              <ul className="flex flex-col gap-1.5 text-sm">
                {a.assignments.map((x) => (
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
