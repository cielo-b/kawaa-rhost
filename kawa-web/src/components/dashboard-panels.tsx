'use client';

import type { ReactNode } from 'react';

import { TopAgentsCard } from '@/components/top-agents-card';
import { LinkButton } from '@/components/ui/button';
import { BarList, Columns, Donut, KpiTile } from '@/components/ui/charts';
import { Banner, Card, Empty, Loading } from '@/components/ui/layout';
import { api } from '@/lib/api';
import {
  countBy,
  labourByDay,
  organizationsByStatus,
  receivableSplit,
  spendByCategory,
  stockByGrade,
  topOwed,
  totalOwed,
  type PanelId,
} from '@/lib/dashboard';
import { lastDays } from '@/lib/datetime';
import { LABOUR_CURRENCY, mergeReports } from '@/lib/labour';
import type {
  Expense,
  Facility,
  Farmer,
  FarmerOwed,
  LabourReport,
  Organization,
  StockOnHand,
  StockReceivables,
  StockSales,
} from '@/lib/models';
import { formatAmount, parseAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { mergeReceivables } from '@/lib/receivables';
import { useResource, type Resource } from '@/lib/resource';
import { useSession } from '@/lib/session';

const PERIOD_DAYS = 30;

const kg = (v: number) => `${Math.round(v).toLocaleString('en')} kg`;
const cents = (v: string) => parseAmount(v) ?? 0;
const sumCents = (list: string[]) => list.reduce((t, v) => t + cents(v), 0);

/** A titled card that shows loading and failure itself, so one slow panel never blanks the rest. */
function Panel<T>({
  title,
  resource,
  empty,
  isEmpty,
  link,
  children,
}: {
  title: string;
  resource: Resource<T>;
  empty: string;
  isEmpty: (value: T) => boolean;
  link?: { href: string; label: string };
  children: (value: T) => ReactNode;
}) {
  return (
    <Card heading={title}>
      {resource.error ? (
        <Banner kind="danger">{errorMessage(resource.error)}</Banner>
      ) : resource.isLoading ? (
        <Loading />
      ) : isEmpty(resource.value) ? (
        <Empty title={empty} />
      ) : (
        <div className="flex flex-col gap-4">
          {children(resource.value)}
          {link ? (
            <div>
              <LinkButton href={link.href} variant="secondary" size="sm">
                {link.label}
              </LinkButton>
            </div>
          ) : null}
        </div>
      )}
    </Card>
  );
}

/**
 * The charts for this user's role. `panels` says which ones (see panelsFor);
 * each loads on its own and each endpoint is one the user's permission already
 * opens, so no panel can 403 for the role it was chosen for.
 */
export function DashboardPanels({ panels }: { panels: PanelId[] }) {
  const session = useSession();
  const needsSites = panels.some((p) => ['stock', 'sales', 'receivables', 'labour'].includes(p));
  const facilities = useResource<Facility[]>(
    () => (needsSites ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [needsSites],
  );
  const stations = facilities.value.filter((f) => f.type === 'washing_station');
  const where = (codes: string[]) =>
    stations.filter((s) => codes.some((c) => session.can(c, s.id))).map((s) => s.id);

  const range = lastDays(PERIOD_DAYS);
  const has = (id: PanelId) => panels.includes(id);

  return (
    <div className="grid gap-5 lg:grid-cols-2">
      {has('sales') ? (
        <SalesPanel
          ids={where(['stock.price.view', 'stock.price.set', 'stock.payment.record'])}
          ready={!facilities.isLoading}
          range={range}
        />
      ) : null}
      {has('receivables') ? (
        <ReceivablesPanel
          ids={where(['stock.price.view', 'stock.price.set', 'stock.payment.record'])}
          ready={!facilities.isLoading}
          range={lastDays(90)}
        />
      ) : null}
      {has('farmerDebt') ? <FarmerDebtPanel /> : null}
      {has('expenses') ? <ExpensesPanel range={range} /> : null}
      {has('stock') ? (
        <StockPanel ids={where(['stock.read'])} ready={!facilities.isLoading} />
      ) : null}
      {has('labour') ? (
        <LabourPanel
          ids={where(['labour.read'])}
          ready={!facilities.isLoading}
          range={lastDays(14)}
        />
      ) : null}
      {has('agents') ? <TopAgentsCard /> : null}
      {has('farmers') ? <FarmersPanel /> : null}
      {has('organizations') ? <OrganizationsPanel /> : null}
    </div>
  );
}

interface SiteScope {
  ids: string[];
  /** The facility list has loaded, so an empty `ids` really means none. */
  ready: boolean;
}

function SalesPanel({ ids, ready, range }: SiteScope & { range: { from: string; to: string } }) {
  const sales = useResource<StockSales[]>(
    () =>
      Promise.all(
        ids.map((id) =>
          api.get<StockSales>('/stock/sales', { facility_id: id, from: range.from, to: range.to }),
        ),
      ),
    [],
    [ids.join(','), ready, range.from, range.to],
  );
  const currency = sales.value[0]?.currency ?? 'RWF';
  const money = (c: number) => `${formatAmount(c, currency)} ${currency}`;
  return (
    <Panel
      title={`Coffee sold, last ${PERIOD_DAYS} days`}
      resource={sales}
      empty="Nothing sold in this period"
      isEmpty={(all) => !ready || all.every((s) => s.items.length === 0)}
      link={{ href: '/finance/station-sales', label: 'All sales' }}
    >
      {(all) => {
        const amount = sumCents(all.map((s) => s.amount));
        const sold = all.reduce((t, s) => t + Number(s.total_kg), 0);
        const byGrade = new Map<string, number>();
        for (const s of all)
          for (const g of s.by_grade)
            byGrade.set(
              g.grade_name ?? 'No grade',
              (byGrade.get(g.grade_name ?? 'No grade') ?? 0) + cents(g.amount),
            );
        return (
          <>
            <div className="grid gap-3 sm:grid-cols-2">
              <KpiTile label="Sales" value={money(amount)} />
              <KpiTile label="Coffee sold" value={kg(sold)} />
            </div>
            <BarList
              label="Sales by grade"
              rows={[...byGrade]
                .map(([label, value]) => ({ label, value }))
                .sort((a, b) => b.value - a.value)}
              format={(c) => money(c)}
            />
          </>
        );
      }}
    </Panel>
  );
}

function ReceivablesPanel({
  ids,
  ready,
  range,
}: SiteScope & { range: { from: string; to: string } }) {
  const owed = useResource<StockReceivables | null>(
    () =>
      ids.length === 0
        ? Promise.resolve(null)
        : Promise.all(
            ids.map((id) =>
              api.get<StockReceivables>('/stock/receivables', {
                facility_id: id,
                from: range.from,
                to: range.to,
              }),
            ),
          ).then((all) => (all.length === 1 ? (all[0] ?? null) : mergeReceivables(all))),
    null,
    [ids.join(','), ready, range.from, range.to],
  );
  const currency = owed.value?.currency ?? 'RWF';
  const money = (c: number) => `${formatAmount(c, currency)} ${currency}`;
  return (
    <Panel
      title="What buyers owe"
      resource={owed}
      empty="No priced sales yet"
      isEmpty={(r) => !ready || r === null || receivableSplit(r).total === 0}
      link={{ href: '/finance/buyers', label: 'Buyers' }}
    >
      {(r) => {
        const s = receivableSplit(r);
        return (
          <Donut
            label="Paid on the last 90 days’ sales, beside everything still owed and late"
            format={money}
            centre={
              <>
                <span className="text-xs text-muted">Still owed</span>
                <span className="text-sm font-bold text-ink">{money(s.current + s.overdue)}</span>
              </>
            }
            slices={[
              { label: 'Paid', value: s.paid, tone: 0 },
              { label: 'Owed, not late', value: s.current, tone: 3 },
              { label: 'Late', value: s.overdue, tone: 2 },
            ]}
          />
        );
      }}
    </Panel>
  );
}

function StockPanel({ ids, ready }: SiteScope) {
  const stock = useResource<StockOnHand[]>(
    () => Promise.all(ids.map((id) => api.get<StockOnHand>('/stock/on-hand', { facility_id: id }))),
    [],
    [ids.join(','), ready],
  );
  return (
    <Panel
      title="Coffee in stock"
      resource={stock}
      empty="No coffee in stock"
      isEmpty={(all) => !ready || stockByGrade(all).length === 0}
      link={{ href: '/stock', label: 'Stock' }}
    >
      {(all) => (
        <>
          <KpiTile
            label="Held now"
            value={kg(all.reduce((t, s) => t + Number(s.total_kg), 0))}
            hint={`${all.length} ${all.length === 1 ? 'station' : 'stations'}`}
          />
          <BarList label="Kilos in stock by grade" rows={stockByGrade(all)} format={kg} />
        </>
      )}
    </Panel>
  );
}

function ExpensesPanel({ range }: { range: { from: string; to: string } }) {
  const expenses = useResource<Expense[]>(
    () => api.items<Expense>('/expenses', { from: range.from, to: range.to }),
    [],
    [range.from, range.to],
  );
  return (
    <Panel
      title={`Spending, last ${PERIOD_DAYS} days`}
      resource={expenses}
      empty="No expenses in this period"
      isEmpty={(list) => list.length === 0}
      link={{ href: '/finance/expenses', label: 'Expenses' }}
    >
      {(list) => {
        const currency = list[0]?.currency ?? 'RWF';
        const money = (c: number) => `${formatAmount(c, currency)} ${currency}`;
        const live = list.filter((e) => e.status === 'approved' || e.status === 'pending');
        const waiting = list.filter((e) => e.status === 'pending').length;
        return (
          <>
            <div className="grid gap-3 sm:grid-cols-2">
              <KpiTile label="Spent" value={money(sumCents(live.map((e) => e.amount)))} />
              <KpiTile
                label="Waiting for approval"
                value={waiting}
                tone={waiting > 0 ? 'warn' : 'ink'}
              />
            </div>
            <BarList label="Spending by category" rows={spendByCategory(list)} format={money} />
          </>
        );
      }}
    </Panel>
  );
}

function FarmerDebtPanel() {
  const owed = useResource<FarmerOwed[]>(
    () => api.items<FarmerOwed>('/farmer-payments/owed'),
    [],
    [],
  );
  return (
    <Panel
      title="Owed to farmers"
      resource={owed}
      empty="No farmer is waiting to be paid"
      isEmpty={(list) => list.length === 0}
      link={{ href: '/finance/farmer-payments', label: 'Farmer payments' }}
    >
      {(list) => {
        const money = (c: number) => `${formatAmount(c, 'RWF')} RWF`;
        return (
          <>
            <KpiTile
              label="Total owed"
              value={money(totalOwed(list))}
              hint={`${list.length} ${list.length === 1 ? 'farmer' : 'farmers'}`}
              tone="warn"
            />
            <BarList label="Farmers owed the most" rows={topOwed(list)} format={money} />
          </>
        );
      }}
    </Panel>
  );
}

function LabourPanel({ ids, ready, range }: SiteScope & { range: { from: string; to: string } }) {
  const report = useResource<LabourReport | null>(
    () =>
      ids.length === 0
        ? Promise.resolve(null)
        : Promise.all(
            ids.map((id) =>
              api.get<LabourReport>('/labour/report', {
                facility_id: id,
                from: range.from,
                to: range.to,
              }),
            ),
          ).then((all) => (all.length === 1 ? (all[0] ?? null) : mergeReports(all))),
    null,
    [ids.join(','), ready, range.from, range.to],
  );
  const money = (c: number) => `${formatAmount(c, LABOUR_CURRENCY)} ${LABOUR_CURRENCY}`;
  return (
    <Panel
      title="Daily workers, last 14 days"
      resource={report}
      empty="No labour in this period"
      isEmpty={(r) => !ready || r === null || r.days.length === 0}
      link={{ href: '/labour', label: 'Daily workers' }}
    >
      {(r) => (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            <KpiTile label="Cost" value={money(cents(r!.cost))} />
            <KpiTile
              label="Still owed to workers"
              value={money(cents(r!.owed))}
              tone={cents(r!.owed) > 0 ? 'warn' : 'ink'}
            />
          </div>
          <Columns label="Labour cost per day" rows={labourByDay(r)} format={money} />
        </>
      )}
    </Panel>
  );
}

const MEMBERSHIP: Record<Farmer['membership_status'], string> = {
  member: 'Members',
  non_member: 'Not members',
  applicant: 'Applicants',
};

/** A status keeps its colour whatever its rank, so "applicant" is never green one day and amber the next. */
const MEMBER_TONE: Record<Farmer['membership_status'], number> = {
  member: 0,
  applicant: 1,
  non_member: 3,
};

function FarmersPanel() {
  const farmers = useResource<Farmer[]>(() => api.all<Farmer>('/farmers'), [], []);
  return (
    <Panel
      title="Farmers"
      resource={farmers}
      empty="No farmers registered yet"
      isEmpty={(list) => list.length === 0}
      link={{ href: '/farmers', label: 'Farmers' }}
    >
      {(list) => (
        <Donut
          label="Farmers by membership"
          format={(n) => String(n)}
          centre={
            <>
              <span className="text-xl font-bold text-ink">{list.length}</span>
              <span className="text-xs text-muted">farmers</span>
            </>
          }
          slices={countBy(list, (f) => f.membership_status).map((r) => ({
            label: MEMBERSHIP[r.label as Farmer['membership_status']],
            value: r.value,
            tone: MEMBER_TONE[r.label as Farmer['membership_status']],
          }))}
        />
      )}
    </Panel>
  );
}

const ORG_TONE: Record<string, number> = { Active: 0, Suspended: 1, Closed: 2 };

function OrganizationsPanel() {
  const orgs = useResource<Organization[]>(() => api.items<Organization>('/organizations'), [], []);
  return (
    <Panel
      title="Organizations"
      resource={orgs}
      empty="No organization yet"
      isEmpty={(list) => list.length === 0}
      link={{ href: '/organizations', label: 'Organizations' }}
    >
      {(list) => (
        <Donut
          label="Organizations by status"
          format={(n) => String(n)}
          centre={
            <>
              <span className="text-xl font-bold text-ink">{list.length}</span>
              <span className="text-xs text-muted">in all</span>
            </>
          }
          slices={organizationsByStatus(list).map((r) => ({
            ...r,
            tone: ORG_TONE[r.label] ?? 3,
          }))}
        />
      )}
    </Panel>
  );
}
