'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { Modal } from '@/components/ui/modal';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { Select } from '@/components/ui/select';
import {
  MONEY_SHOW_OPTIONS,
  byAttention,
  filterPositions,
  type MoneyShow,
  floatOverspent,
  hasSomethingToSettle,
  settledSummary,
  stationBalance,
  stationLineText,
  totals,
} from '@/lib/agent-money';
import { api } from '@/lib/api';
import type { AgentMoney, AgentSettlement, FloatKind } from '@/lib/models';
import { formatAmount, formatPerKg, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSeasonChoice } from '@/lib/use-season';
import { FloatForm } from './float-form';

/**
 * The accountant's view of agent money. Reading it needs one of the cash
 * permissions or agent.read; handing cash over and drawing up statements are
 * each gated below.
 */
export default function AgentCashPage() {
  return (
    <Guard
      permissions={[
        'agent.read',
        'cash.count',
        'cash.float.issue',
        'payment.create',
        'cash.reimburse.approve',
      ]}
    >
      <AgentCash />
    </Guard>
  );
}

/**
 * Who is holding the cooperative's cash, and who is owed money.
 *
 * Three things an agent's money can be, and the screen keeps them apart on
 * purpose: the float is the cooperative's cash in the agent's pocket, own money
 * is what the agent has lent the cooperative by buying with their own notes,
 * and commission is what they have earned. The first has to come back; the
 * other two have to be paid out, together, on a statement.
 *
 * Nothing here is a running total kept by hand: the API adds the records up
 * every time, so a float handed over in the office and a delivery recorded in
 * the hills cannot drift apart.
 */
function AgentCash() {
  const user = useSession();
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;
  const [handing, setHanding] = useState<{ agent: AgentMoney; kind: FloatKind } | null>(null);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState('');
  /** The agent whose statement is being drawn up. */
  const [settling, setSettling] = useState<string | null>(null);
  const [search, setSearch] = useState('');
  const [show, setShow] = useState<MoneyShow>('all');
  const [siteFilter, setSiteFilter] = useState('');

  const positions = useResource<AgentMoney[]>(
    () =>
      seasonId
        ? api.items<AgentMoney>('/agent-cash', { session_id: seasonId })
        : Promise.resolve([]),
    [],
    [seasonId],
  );

  const canIssue = user.can('cash.float.issue');
  const canSettle = user.can('payment.create');
  const all = byAttention(positions.value);
  const rows = filterPositions(all, { text: search, show }).filter(
    (m) => !siteFilter || m.sites.some((s) => s.facility_id === siteFilter),
  );
  const currency = all[0]?.currency ?? 'RWF';
  const sums = totals(rows);
  // The sites agents work at, from their positions, so the filter needs nothing beyond them.
  const siteOptions = [
    ...new Map(all.flatMap((m) => m.sites).map((x) => [x.facility_id, x.facility_name])).entries(),
  ]
    .map(([value, label]) => ({ value, label }))
    .sort((a, b) => a.label.localeCompare(b.label));

  /** Draws up a statement for everything the cooperative owes this agent. */
  const settle = async (agent: AgentMoney) => {
    setFailure('');
    setDone('');
    setSettling(agent.agent_id);
    try {
      const statement = await api.post<AgentSettlement>(`/agents/${agent.agent_id}/settlements`, {
        session_id: agent.session_id,
      });
      setDone(
        `Statement for ${agent.full_name}: ${formatPrice(statement.total_amount, statement.currency)}. It needs approving before it can be paid.`,
      );
      positions.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSettling(null);
    }
  };

  return (
    <>
      <PageHeader
        title="Agent money"
        subtitle="Cash the cooperative has given each agent, money they have put in themselves, and the commission they have earned."
      >
        <LinkButton href="/finance/agent-settlements" variant="secondary">
          Statements
        </LinkButton>
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty title="No season" hint="Agent money is counted per buying season.">
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <SeasonPicker
              seasons={seasons.seasons}
              selectedId={seasonId}
              onSelect={seasons.select}
            />
          </Card>

          {positions.isLoading ? (
            <Loading label="Adding up agent money…" />
          ) : positions.error ? (
            <Banner kind="danger">{errorMessage(positions.error)}</Banner>
          ) : all.length === 0 ? (
            <Empty
              title="No agents"
              hint="Agent money appears once a field agent is assigned to a site in this season."
            >
              <LinkButton href="/agents" variant="secondary">
                Agents
              </LinkButton>
            </Empty>
          ) : (
            <>
              <div className="grid gap-4 sm:grid-cols-3">
                <Totals
                  label="Cooperative cash with agents"
                  value={formatAmount(sums.inHand, currency)}
                  currency={currency}
                />
                <Totals
                  label="Owed to agents"
                  value={formatAmount(sums.owed, currency)}
                  currency={currency}
                />
                <Totals
                  label="Commission earned"
                  value={formatAmount(sums.commission, currency)}
                  currency={currency}
                />
              </div>

              {done ? <Banner kind="ok">{done}</Banner> : null}
              {failure ? <Banner kind="danger">{failure}</Banner> : null}

              <p className="text-sm text-muted">
                The washing station weighs each load by grade. Each grade’s kilos account for
                cooperative money at the paid-now price the sending site had when the load left.
              </p>

              <Card>
                <div className="grid gap-4 sm:grid-cols-3">
                  <FilterInput label="Search agents">
                    <input
                      type="search"
                      value={search}
                      placeholder="Name or code"
                      className={FILTER_CLASS}
                      onChange={(e) => setSearch(e.target.value)}
                    />
                  </FilterInput>
                  <FilterInput label="Show">
                    <select
                      value={show}
                      className={FILTER_CLASS}
                      onChange={(e) => setShow(e.target.value as MoneyShow)}
                    >
                      {MONEY_SHOW_OPTIONS.map((o) => (
                        <option key={o.value} value={o.value}>
                          {o.label}
                        </option>
                      ))}
                    </select>
                  </FilterInput>
                  <FilterInput label="Site">
                    <Select
                      value={siteFilter}
                      className={FILTER_CLASS}
                      onChange={setSiteFilter}
                      placeholder="All sites"
                      options={siteOptions}
                    />
                  </FilterInput>
                </div>
              </Card>

              {rows.length === 0 ? (
                <Empty title="No matching agents" hint="Change or clear the filters above." />
              ) : (
                <Card padded={false}>
                  <Table caption="Agent money this season">
                    <thead>
                      <tr>
                        <th scope="col" className={TH}>
                          Agent
                        </th>
                        <th scope="col" className={TH}>
                          Cash in hand
                        </th>
                        <th scope="col" className={TH}>
                          Station weight accounts for
                        </th>
                        <th scope="col" className={TH}>
                          Their own money
                        </th>
                        <th scope="col" className={TH}>
                          Commission
                        </th>
                        <th scope="col" className={TH}>
                          Owed now
                        </th>
                        <th scope="col" className={TH}>
                          <span className="sr-only">Actions</span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((m) => (
                        <tr key={m.agent_id}>
                          <th scope="row" className={`${TD} font-semibold text-ink`}>
                            {m.full_name}
                            <span className="block font-mono text-xs font-normal text-muted">
                              {m.agent_code}
                            </span>
                          </th>
                          <td className={TD}>
                            {formatPrice(m.float_in_hand, m.currency)}
                            {floatOverspent(m) ? (
                              <span className="block">
                                <Tag kind="danger">More spent than given</Tag>
                              </span>
                            ) : (
                              <span className="block text-xs text-muted">
                                {formatPrice(m.float_issued, m.currency)} given ·{' '}
                                {formatPrice(m.float_spent, m.currency)} spent
                              </span>
                            )}
                          </td>
                          <td className={TD}>
                            <StationCell money={m} />
                          </td>
                          <td className={TD}>{formatPrice(m.own_money_spent, m.currency)}</td>
                          <td className={TD}>
                            {formatPrice(m.commission_earned, m.currency)}
                            <span className="block text-xs text-muted">
                              {Number(m.commission_per_kg) > 0
                                ? `${formatPerKg(m.commission_per_kg, m.currency)} · ${m.commission_kg} kg`
                                : 'No rate set'}
                            </span>
                          </td>
                          <td className={TD}>
                            {formatPrice(m.owed_unclaimed, m.currency)}
                            <span className="block text-xs text-muted">{settledSummary(m)}</span>
                          </td>
                          <td className={`${TD} whitespace-nowrap`}>
                            <div className="flex flex-wrap gap-2">
                              {canIssue ? (
                                <>
                                  <Button
                                    variant="secondary"
                                    onPress={() => {
                                      setDone('');
                                      setHanding({ agent: m, kind: 'issued' });
                                    }}
                                  >
                                    Give cash
                                  </Button>
                                  <Button
                                    variant="ghost"
                                    onPress={() => {
                                      setDone('');
                                      setHanding({ agent: m, kind: 'returned' });
                                    }}
                                  >
                                    Cash back
                                  </Button>
                                </>
                              ) : null}
                              {canSettle && hasSomethingToSettle(m) ? (
                                <Button
                                  variant="ghost"
                                  busy={settling === m.agent_id}
                                  disabled={settling !== null && settling !== m.agent_id}
                                  onPress={() => void settle(m)}
                                >
                                  Draw up statement
                                </Button>
                              ) : null}
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </Table>
                </Card>
              )}

              {handing ? (
                <Modal
                  label={
                    handing.kind === 'issued'
                      ? 'Give cash to an agent'
                      : 'Take cash back from an agent'
                  }
                  size="md"
                  onClose={() => setHanding(null)}
                >
                  <FloatForm
                    agent={handing.agent}
                    kind={handing.kind}
                    onClose={() => setHanding(null)}
                    onSaved={(message) => {
                      setHanding(null);
                      setDone(message);
                      positions.reload();
                    }}
                  />
                </Modal>
              ) : null}
            </>
          )}
        </div>
      )}
    </>
  );
}

const FILTER_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink placeholder:text-muted/60';

function FilterInput({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
      {label}
      {children}
    </label>
  );
}

/** The station kilos of the agent's loads, what they account for, and what is left. */
function StationCell({ money }: { money: AgentMoney }) {
  const balance = stationBalance(money);
  const weighed = `${Number(money.station_kg).toLocaleString('en-US')} kg weighed`;
  const waiting =
    Number(money.on_the_way_kg) > 0
      ? ` · ${Number(money.on_the_way_kg).toLocaleString('en-US')} kg not weighed yet`
      : '';
  const breakdown =
    money.station_lines.length > 0 ? (
      <ul className="mt-1 text-xs text-muted">
        {money.station_lines.map((line) => (
          <li
            key={`${line.facility_id}-${line.grade_id}-${line.price_per_kg}`}
            className={line.value === null ? 'font-semibold text-warn' : undefined}
          >
            {stationLineText(line, money.station_lines, money.currency)}
          </li>
        ))}
      </ul>
    ) : null;
  if (balance.kind === 'unset') {
    return (
      <>
        <span className="text-muted">Not valued</span>
        <span className="block text-xs text-muted">
          {weighed}
          {waiting}
        </span>
        {breakdown}
      </>
    );
  }
  return (
    <>
      {formatPrice(money.station_value ?? '0', money.currency)}
      <span className="block text-xs text-muted">
        {weighed}
        {waiting}
      </span>
      {breakdown}
      <span className="mt-1 block">
        {balance.kind === 'left' ? (
          <Tag kind="warn">
            {formatAmount(balance.cents, money.currency)} {money.currency} to explain
          </Tag>
        ) : balance.kind === 'over' ? (
          <Tag kind="ok">
            Covered, {formatAmount(balance.cents, money.currency)} {money.currency} over
          </Tag>
        ) : (
          <Tag kind="ok">Covered</Tag>
        )}
      </span>
    </>
  );
}

function Totals({ label, value, currency }: { label: string; value: string; currency: string }) {
  return (
    <Card>
      <p className="text-sm font-semibold text-muted">{label}</p>
      <p className="mt-1 text-2xl font-bold text-ink">
        {value} <span className="text-sm font-semibold text-muted">{currency}</span>
      </p>
    </Card>
  );
}
