'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Banner, Card, Loading } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import { COFFEE_FORMS, type StockSales } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { carrierText, gradeText, kgText } from '@/lib/stock';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';
const QUICK = [
  { days: 30, label: '30 days' },
  { days: 90, label: '90 days' },
  { days: 365, label: 'A year' },
];
const formLabel = (f: string) => COFFEE_FORMS.find((x) => x.value === f)?.label ?? f;

/**
 * What the station sold: each line with its buyer, kilos, price per kg and what it came
 * to, and what a kilo sold for on average, overall and by grade. The price is kept when
 * the sale is recorded, so a later change of price never alters an old sale.
 */
export function SalesTab({ facilityId }: { facilityId: string }) {
  const [range, setRange] = useState(() => lastDays(30));
  const [search, setSearch] = useState('');

  const sales = useResource<StockSales | null>(
    () =>
      api.get<StockSales>('/stock/sales', {
        facility_id: facilityId,
        from: range.from,
        to: range.to,
      }),
    null,
    [facilityId, range.from, range.to],
  );
  const data = sales.value;
  const money = (v: string) =>
    `${formatPrice(v, data?.currency ?? 'RWF')} ${data?.currency ?? ''}`.trim();
  const q = search.trim().toLowerCase();
  const items = (data?.items ?? []).filter(
    (l) =>
      q === '' ||
      [l.buyer, l.grade_name, l.reference, l.by, l.carrier_name, l.carrier_plate].some((t) =>
        (t ?? '').toLowerCase().includes(q),
      ),
  );

  return (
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
          {QUICK.map((qr) => {
            const next = lastDays(qr.days);
            const active = next.from === range.from && next.to === range.to;
            return (
              <Button
                key={qr.days}
                size="sm"
                variant={active ? 'primary' : 'ghost'}
                onPress={() => setRange(next)}
              >
                {qr.label}
                {active ? <span className="sr-only"> (selected)</span> : null}
              </Button>
            );
          })}
          <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
            Search sales
            <input
              type="search"
              value={search}
              placeholder="Buyer, grade, carrier or reference"
              autoComplete="off"
              className={FILTER_CLASS}
              onChange={(e) => setSearch(e.target.value)}
            />
          </label>
        </div>
      </Card>

      {sales.error ? <Banner kind="danger">{errorMessage(sales.error)}</Banner> : null}
      {!data ? (
        <Loading label="Loading the sales…" />
      ) : (
        <>
          {Number(data.unpriced_kg) > 0 ? (
            <Banner kind="warn">
              {kgText(data.unpriced_kg)} in {data.unpriced_lines} line
              {data.unpriced_lines === 1 ? '' : 's'} has gone out as a sale but has no price yet, so
              it is not counted below. Set the prices on the Send-outs tab.
            </Banner>
          ) : null}
          <div className="grid gap-4 sm:grid-cols-3">
            <Card>
              <p className="text-sm font-semibold text-muted">Sold</p>
              <p className="mt-1 text-2xl font-bold text-ink">{kgText(data.total_kg)}</p>
              <p className="mt-1 text-xs text-muted">{data.total_sacks} sacks</p>
            </Card>
            <Card>
              <p className="text-sm font-semibold text-muted">Came to</p>
              <p className="mt-1 text-2xl font-bold text-ink">{money(data.amount)}</p>
            </Card>
            <Card>
              <p className="text-sm font-semibold text-muted">Average price per kg</p>
              <p className="mt-1 text-2xl font-bold text-ink">
                {data.avg_price_per_kg ? money(data.avg_price_per_kg) : '—'}
              </p>
            </Card>
          </div>

          <Card padded={false}>
            <Table caption="Sales by grade">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Grade
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Kilos sold
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Came to
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Average per kg
                  </th>
                </tr>
              </thead>
              <tbody>
                {data.by_grade.length === 0 ? (
                  <tr>
                    <td colSpan={4} className={`${TD} text-muted`}>
                      Nothing was sold in these dates.
                    </td>
                  </tr>
                ) : (
                  data.by_grade.map((g) => (
                    <tr key={`${g.grade_id ?? 'none'}|${g.coffee_form}`}>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {gradeText(g.grade_name, formLabel(g.coffee_form))}
                      </th>
                      <td className={`${TD} text-right`}>{kgText(g.kg)}</td>
                      <td className={`${TD} text-right`}>{money(g.amount)}</td>
                      <td className={`${TD} text-right font-semibold`}>
                        {money(g.avg_price_per_kg)}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </Table>
          </Card>

          <Card padded={false}>
            <Table caption="Sales">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    When
                  </th>
                  <th scope="col" className={TH}>
                    Buyer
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
                  <th scope="col" className={`${TH} text-right`}>
                    Amount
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
                {items.length === 0 ? (
                  <tr>
                    <td colSpan={10} className={`${TD} text-muted`}>
                      {data.items.length === 0
                        ? 'Nothing was sold in these dates.'
                        : 'No sale matches this search.'}
                    </td>
                  </tr>
                ) : (
                  items.map((l) => (
                    <tr key={l.id}>
                      <td className={TD}>{new Date(l.at).toLocaleString()}</td>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {l.buyer}
                      </th>
                      <td className={TD}>{gradeText(l.grade_name, formLabel(l.coffee_form))}</td>
                      <td className={`${TD} text-right`}>{kgText(l.kg)}</td>
                      <td className={`${TD} text-right`}>{l.sacks}</td>
                      <td className={`${TD} text-right`}>{money(l.price_per_kg)}</td>
                      <td className={`${TD} text-right font-semibold`}>{money(l.amount)}</td>
                      <td className={TD}>
                        {carrierText(l)}
                        {l.carrier_phone ? (
                          <span className="block text-xs text-muted">{l.carrier_phone}</span>
                        ) : null}
                      </td>
                      <td className={`${TD} font-mono`}>{l.reference ?? '—'}</td>
                      <td className={TD}>{l.by ?? '—'}</td>
                    </tr>
                  ))
                )}
              </tbody>
            </Table>
          </Card>
        </>
      )}
    </div>
  );
}
