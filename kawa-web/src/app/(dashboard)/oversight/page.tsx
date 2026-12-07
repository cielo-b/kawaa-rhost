'use client';

import { useState } from 'react';

import { CooperativeReport } from '@/components/oversight/report';
import { Traceability } from '@/components/oversight/traceability';
import { Guard } from '@/components/guards';

import { useSession } from '@/lib/session';
import { ServerPager } from '@/components/ui/server-pager';
import { useDebounced, useServerPage } from '@/lib/server-pages';
import { Select } from '@/components/ui/select';
import { Tabs } from '@/components/ui/tabs';
import { TD, TH, Table } from '@/components/ui/table';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { MIN_SEARCH, isTooShort, searchTerm } from '@/lib/farmers';
import {
  type OversightFarmer,
  type OversightFinance,
  type OversightPrice,
  type OversightSeason,
  type OversightStockRow,
  type RegulatorCooperative,
} from '@/lib/models';
import { oversightTabs, type OversightTab } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

export default function OversightPage() {
  const session = useSession();
  if (!session.isRegulator) {
    return <Banner kind="warn">This page is for regulators.</Banner>;
  }
  return (
    <Guard permissions={['oversight.view']}>
      <Oversight />
    </Guard>
  );
}

function Oversight() {
  const [chosen, setChosen] = useState('');
  /** The cooperative the overview linked to, shown until another is picked here. */
  const linked = useQueryParam('coop');
  const [tab, setTab] = useState<OversightTab>('report');
  const { can } = useSession();
  /** The season picked for one cooperative; another cooperative starts again at its latest. */
  const [picked, setPicked] = useState<{ coop: string; season: string } | null>(null);

  const list = useResource(
    () => api.items<RegulatorCooperative>('/oversight/cooperatives'),
    [] as RegulatorCooperative[],
    [],
  );
  // Derived: the first cooperative until the user picks one.
  const coop = list.value.find((c) => c.id === (chosen || linked)) ?? list.value[0];
  const tabs = oversightTabs(coop?.scopes ?? [], can);
  const active = tabs.find((t) => t.id === tab)?.id ?? 'report';

  const seasons = useResource(
    () =>
      coop
        ? api.items<OversightSeason>(`/oversight/cooperatives/${coop.id}/seasons`)
        : Promise.resolve([]),
    [] as OversightSeason[],
    [coop?.id ?? ''],
  );
  // The latest season until the user picks another, or "all"; the API lists latest first.
  const season =
    picked && picked.coop === coop?.id ? picked.season : (seasons.value[0]?.id ?? ALL_SEASONS);

  return (
    <>
      <PageHeader
        title="Cooperatives"
        subtitle="What you are allowed to view of the cooperatives you oversee. Read only."
      />
      {list.isLoading ? (
        <Loading />
      ) : list.error ? (
        <Banner kind="danger">{errorMessage(list.error)}</Banner>
      ) : !coop ? (
        <Empty
          title="No cooperatives yet"
          hint="An administrator grants a regulator access to each cooperative when registering it."
        />
      ) : (
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-end gap-4 print:hidden">
            <label className="flex w-full max-w-sm flex-col gap-1 text-sm font-semibold text-ink">
              Cooperative
              <Select
                aria-label="Cooperative"
                value={coop.id}
                onChange={setChosen}
                search
                options={list.value.map((c) => ({ value: c.id, label: c.name }))}
              />
            </label>
            <label className="flex w-full max-w-xs flex-col gap-1 text-sm font-semibold text-ink">
              Season
              <Select
                aria-label="Season"
                value={season}
                onChange={(value) => setPicked({ coop: coop.id, season: value })}
                options={[
                  ...seasons.value.map((s) => ({ value: s.id, label: `${s.name} (${s.code})` })),
                  { value: ALL_SEASONS, label: 'All seasons' },
                ]}
              />
            </label>
          </div>
          {active === 'stock' || active === 'farmers' ? (
            <p className="text-sm text-muted">
              {active === 'stock' ? 'Stock' : 'The farmer register'} is shown as it stands today,
              whichever season is chosen.
            </p>
          ) : null}
          <Tabs
            label="What you may view"
            value={active}
            onChange={(id) => setTab(id as OversightTab)}
            items={tabs.map((t) => ({
              id: t.id,
              label: t.label,
              content: (
                <Panel
                  key={`${coop.id}-${t.id}-${season}`}
                  coopId={coop.id}
                  tab={t.id}
                  season={season}
                  cooperative={coop.name}
                  seasonName={seasons.value.find((s) => s.id === season)?.name ?? 'All seasons'}
                />
              ),
            }))}
          />
        </div>
      )}
    </>
  );
}

/** The choice that means every season. */
const ALL_SEASONS = 'all';

/** The query for a season choice: nothing for all of them. */
const seasonQuery = (season: string) => (season === ALL_SEASONS ? {} : { season_id: season });

function Panel({
  coopId,
  tab,
  season,
  cooperative,
  seasonName,
}: {
  coopId: string;
  tab: OversightTab;
  season: string;
  cooperative: string;
  seasonName: string;
}) {
  switch (tab) {
    case 'report':
      return (
        <CooperativeReport
          coopId={coopId}
          query={seasonQuery(season)}
          cooperative={cooperative}
          season={seasonName}
        />
      );
    case 'traceability':
      return (
        <Traceability
          coopId={coopId}
          query={seasonQuery(season)}
          cooperative={cooperative}
          season={seasonName}
        />
      );
    case 'stock':
      return <Stock coopId={coopId} />;
    case 'farmers':
      return <Farmers coopId={coopId} />;
    case 'prices':
      return <Prices coopId={coopId} season={season} />;
    case 'transactions':
      return <Transactions coopId={coopId} season={season} />;
  }
}

function Stock({ coopId }: { coopId: string }) {
  const stock = useResource(
    () => api.items<OversightStockRow>(`/oversight/cooperatives/${coopId}/stock`),
    [] as OversightStockRow[],
    [coopId],
  );
  if (stock.isLoading) return <Loading />;
  if (stock.error) return <Banner kind="danger">{errorMessage(stock.error)}</Banner>;
  return <StockTable rows={stock.value} />;
}

function Farmers({ coopId }: { coopId: string }) {
  const [search, setSearch] = useState('');
  const q = useDebounced(searchTerm(search));
  const pages = useServerPage<OversightFarmer>(
    (cursor, limit) =>
      api.get(`/oversight/cooperatives/${coopId}/farmers`, {
        limit,
        ...(cursor ? { cursor } : {}),
        ...(q ? { q } : {}),
      }),
    `${coopId}|${q}`,
  );
  return (
    <div className="flex flex-col gap-3">
      <div className="flex max-w-sm flex-col gap-1">
        <input
          type="search"
          aria-label="Search farmers by name or number"
          aria-describedby="oversight-farmer-search-hint"
          placeholder="Search by name or number"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="rounded-field border border-line bg-white px-3 py-2 text-sm"
        />
        <p id="oversight-farmer-search-hint" className="text-xs text-muted" role="status">
          {isTooShort(search) ? `Type at least ${MIN_SEARCH} characters to search.` : ''}
        </p>
      </div>
      {pages.isLoading ? (
        <Loading />
      ) : pages.error ? (
        <Banner kind="danger">{errorMessage(pages.error)}</Banner>
      ) : (
        <FarmersTable rows={pages.items} />
      )}
      <ServerPager
        page={pages.page}
        hasPrevious={pages.hasPrevious}
        hasNext={pages.hasNext}
        size={pages.size}
        shown={pages.items.length}
        busy={pages.isLoading}
        onPrevious={pages.previous}
        onNext={pages.next}
        onSize={pages.setSize}
        noun="farmers"
      />
    </div>
  );
}

function Prices({ coopId, season }: { coopId: string; season: string }) {
  const prices = useResource(
    () =>
      api.items<OversightPrice>(`/oversight/cooperatives/${coopId}/prices`, seasonQuery(season)),
    [] as OversightPrice[],
    [coopId, season],
  );
  if (prices.isLoading) return <Loading />;
  if (prices.error) return <Banner kind="danger">{errorMessage(prices.error)}</Banner>;
  return <PricesTable rows={prices.value} />;
}

/** The latest expenses and payments to farmers, one by one; their totals are in the report. */
function Transactions({ coopId, season }: { coopId: string; season: string }) {
  const finance = useResource<OversightFinance | null>(
    () =>
      api.get<OversightFinance>(`/oversight/cooperatives/${coopId}/finance`, seasonQuery(season)),
    null,
    [coopId, season],
  );
  if (finance.isLoading) return <Loading />;
  if (finance.error) return <Banner kind="danger">{errorMessage(finance.error)}</Banner>;
  const f = finance.value;
  if (!f) return null;
  const money = (v: string) => `${Number(v).toLocaleString()} ${f.currency}`;
  return (
    <div className="flex flex-col gap-6">
      <section aria-labelledby="recent-expenses" className="flex flex-col gap-2">
        <h2 id="recent-expenses" className="text-sm font-bold text-ink">
          Latest expenses
        </h2>
        {f.recent_expenses.length === 0 ? (
          <Empty title="No approved expenses" />
        ) : (
          <Table caption="Latest expenses">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Date
                </th>
                <th scope="col" className={TH}>
                  Category
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Amount
                </th>
              </tr>
            </thead>
            <tbody>
              {f.recent_expenses.map((e, i) => (
                <tr key={i}>
                  <td className={TD}>{e.incurred_on}</td>
                  <th scope="row" className={`${TD} font-medium`}>
                    {e.category}
                  </th>
                  <td className={`${TD} text-right`}>{money(e.amount)}</td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </section>
      <section aria-labelledby="recent-payments" className="flex flex-col gap-2">
        <h2 id="recent-payments" className="text-sm font-bold text-ink">
          Latest payments to farmers
        </h2>
        {f.recent_payments.length === 0 ? (
          <Empty title="No payments yet" />
        ) : (
          <Table caption="Latest payments to farmers">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Paid
                </th>
                <th scope="col" className={TH}>
                  Kind
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Total
                </th>
              </tr>
            </thead>
            <tbody>
              {f.recent_payments.map((p, i) => (
                <tr key={i}>
                  <td className={TD}>{new Date(p.paid_at).toLocaleDateString()}</td>
                  <td className={TD}>{p.kind === 'second' ? 'Second payment' : 'Owed'}</td>
                  <td className={`${TD} text-right`}>{money(p.total_amount)}</td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </section>
    </div>
  );
}

/** "A1 (A)", or just "A2" where the name and the code are the same. */
const categoryLabel = (name: string, code: string) => (name === code ? name : `${name} (${code})`);

/** Narrows a table to one coffee category. The choices are the categories that appear in its rows. */
function CategoryFilter({
  categories,
  value,
  onChange,
}: {
  categories: { code: string; label: string }[];
  value: string;
  onChange: (code: string) => void;
}) {
  if (categories.length < 2) return null;
  return (
    <label className="flex w-full max-w-xs flex-col gap-1 text-sm font-semibold text-ink">
      Category
      <Select
        aria-label="Coffee category"
        value={value}
        onChange={onChange}
        options={[
          { value: '', label: 'All categories' },
          ...categories.map((c) => ({ value: c.code, label: c.label })),
        ]}
      />
    </label>
  );
}

/** The distinct categories among rows, in the order they first appear. */
function categoriesOf<T>(rows: T[], code: (r: T) => string | null, label: (r: T) => string) {
  const seen = new Map<string, string>();
  for (const r of rows) {
    const c = code(r);
    if (c && !seen.has(c)) seen.set(c, label(r));
  }
  return [...seen].map(([c, l]) => ({ code: c, label: l }));
}

function StockTable({ rows }: { rows: OversightStockRow[] }) {
  const [category, setCategory] = useState('');
  if (rows.length === 0) return <Empty title="No stock recorded" />;
  const categories = categoriesOf(
    rows,
    (r) => r.grade_code,
    (r) => categoryLabel(r.grade_name ?? '', r.grade_code ?? ''),
  );
  const shown = category ? rows.filter((r) => r.grade_code === category) : rows;
  // What the shown rows add up to, by form of coffee, so "how much dry parchment" has one answer.
  const totals = new Map<string, number>();
  for (const r of shown) totals.set(r.coffee_form, (totals.get(r.coffee_form) ?? 0) + Number(r.kg));
  return (
    <div className="flex flex-col gap-3">
      <CategoryFilter categories={categories} value={category} onChange={setCategory} />
      <Table caption="Stock by site and category">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              Site
            </th>
            <th scope="col" className={TH}>
              Form
            </th>
            <th scope="col" className={TH}>
              Category
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Kg
            </th>
          </tr>
        </thead>
        <tbody>
          {shown.map((r) => (
            <tr key={`${r.facility_name}-${r.coffee_form}-${r.grade_code ?? ''}`}>
              <th scope="row" className={`${TD} font-medium`}>
                {r.facility_name}
              </th>
              <td className={TD}>{r.coffee_form.replace('_', ' ')}</td>
              <td className={TD}>
                {r.grade_code ? (
                  categoryLabel(r.grade_name ?? '', r.grade_code ?? '')
                ) : (
                  <span className="text-muted">Not by category</span>
                )}
              </td>
              <td className={`${TD} text-right`}>{Number(r.kg).toLocaleString()}</td>
            </tr>
          ))}
        </tbody>
        <tfoot>
          {[...totals].map(([form, kg]) => (
            <tr key={form} className="bg-brand-soft/40">
              <th scope="row" colSpan={3} className={`${TD} font-bold text-ink`}>
                Total {form.replace('_', ' ')}
                {category ? ` · ${category}` : ''}
              </th>
              <td className={`${TD} text-right font-bold text-ink`}>{kg.toLocaleString()}</td>
            </tr>
          ))}
        </tfoot>
      </Table>
    </div>
  );
}

function FarmersTable({ rows }: { rows: OversightFarmer[] }) {
  if (rows.length === 0) return <Empty title="No farmers registered" />;
  return (
    <Table caption="Farmers">
      <thead>
        <tr>
          <th scope="col" className={TH}>
            Name
          </th>
          <th scope="col" className={TH}>
            Number
          </th>
          <th scope="col" className={TH}>
            District
          </th>
          <th scope="col" className={TH}>
            Membership
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((r) => (
          <tr key={r.id}>
            <th scope="row" className={`${TD} font-medium`}>
              {r.full_name}
            </th>
            <td className={TD}>{r.farmer_number}</td>
            <td className={TD}>{r.district ?? '—'}</td>
            <td className={TD}>{r.membership_status.replace('_', ' ')}</td>
          </tr>
        ))}
      </tbody>
    </Table>
  );
}

function PricesTable({ rows }: { rows: OversightPrice[] }) {
  const [category, setCategory] = useState('');
  if (rows.length === 0) return <Empty title="No approved prices" />;
  const categories = categoriesOf(
    rows,
    (r) => r.grade_code,
    (r) => categoryLabel(r.grade_name ?? '', r.grade_code ?? ''),
  );
  const shown = category ? rows.filter((r) => r.grade_code === category) : rows;
  return (
    <div className="flex flex-col gap-3">
      <CategoryFilter categories={categories} value={category} onChange={setCategory} />
      <Table caption="Approved prices by category">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              From
            </th>
            <th scope="col" className={TH}>
              Category
            </th>
            <th scope="col" className={TH}>
              Form
            </th>
            <th scope="col" className={TH}>
              Terms
            </th>
            <th scope="col" className={`${TH} text-right`}>
              Per kg
            </th>
          </tr>
        </thead>
        <tbody>
          {shown.map((r, i) => (
            <tr key={i}>
              <td className={TD}>{new Date(r.effective_from).toLocaleDateString()}</td>
              <th scope="row" className={`${TD} font-medium`}>
                {categoryLabel(r.grade_name, r.grade_code)}
              </th>
              <td className={TD}>{r.coffee_form.replace('_', ' ')}</td>
              <td className={TD}>{r.payment_terms.replace('_', ' ')}</td>
              <td className={`${TD} text-right`}>
                {Number(r.price_per_kg).toLocaleString()} {r.currency}
                {r.below_minimum ? (
                  <span className="ml-2">
                    <Tag kind="danger">Below your minimum</Tag>
                  </span>
                ) : null}
                {r.below_reference ? (
                  <span className="ml-2">
                    <Tag kind="warn">Below cooperative’s floor</Tag>
                  </span>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}
