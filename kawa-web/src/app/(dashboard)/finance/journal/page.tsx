'use client';

import { Fragment, useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { SOURCE_OPTIONS, sourceLabel } from '@/lib/cash-book';
import { lastDays } from '@/lib/datetime';
import type { Journal, LedgerBalance } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

const FILTER_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

const QUICK_RANGES = [
  { days: 1, label: 'Today' },
  { days: 7, label: '7 days' },
  { days: 15, label: '15 days' },
  { days: 30, label: '30 days' },
];

export default function JournalPage() {
  return (
    <Guard orgWide permissions={['ledger.view']}>
      <JournalScreen />
    </Guard>
  );
}

/**
 * The journal: every entry in the books, newest first, with the accounts it debited and credited.
 *
 * The cash book and the Books page are both made from these entries; this is where to answer "why does
 * this account say that?". It only reads. A mistake is never edited away: it shows as the entry and,
 * below it, the entry that cancelled it.
 */
function JournalScreen() {
  const [source, setSource] = useState('');
  const [search, setSearch] = useState('');
  // The Books page links here with an account and the dates it was showing, so a figure can be traced
  // to its entries. What a person then chooses on this page wins over the address.
  const accountInAddress = useQueryParam('account');
  const fromInAddress = useQueryParam('from');
  const toInAddress = useQueryParam('to');
  const [pickedAccount, setPicked] = useState<string | null>(null);
  const [pickedRange, setRange] = useState<{ from: string; to: string } | null>(null);
  const account = pickedAccount ?? accountInAddress ?? '';
  const range =
    pickedRange ??
    (fromInAddress && toInAddress ? { from: fromInAddress, to: toInAddress } : lastDays(1));

  const accounts = useResource<LedgerBalance[]>(
    () => api.items<LedgerBalance>('/ledger/trial-balance'),
    [],
    [],
  );
  const journal = useResource<Journal | null>(
    () =>
      api.get<Journal>('/ledger/journal', {
        from: range.from,
        to: range.to,
        ...(account ? { account_id: account } : {}),
        ...(source ? { source } : {}),
        ...(search.trim() ? { search: search.trim() } : {}),
      }),
    null,
    [range.from, range.to, account, source, search],
  );
  const data = journal.value;
  const money = (v: string) => formatPrice(v, 'RWF');

  return (
    <>
      <PageHeader
        title="Journal"
        subtitle="Every entry in the books, newest first, with the accounts it debited and credited. Nothing here is edited: a mistake shows as the entry and the one that cancelled it."
      />
      <div className="flex flex-col gap-5">
        <Card>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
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
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Account
              <Select
                value={account}
                className={FILTER_CLASS}
                onChange={setPicked}
                placeholder="All accounts"
                options={accounts.value.map((a) => ({
                  value: a.id,
                  label: a.name,
                  hint: a.code,
                }))}
              />
            </label>
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Came from
              <Select
                value={source}
                className={FILTER_CLASS}
                onChange={setSource}
                placeholder="Anything"
                options={SOURCE_OPTIONS}
              />
            </label>
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Words
              <input
                type="search"
                value={search}
                autoComplete="off"
                placeholder="In the description"
                className={FILTER_CLASS}
                onChange={(e) => setSearch(e.target.value)}
              />
            </label>
          </div>
          <div role="group" aria-label="Quick dates" className="mt-3 flex flex-wrap gap-2">
            {QUICK_RANGES.map((q) => {
              const r = lastDays(q.days);
              const active = r.from === range.from && r.to === range.to;
              return (
                <Button
                  key={q.days}
                  size="sm"
                  variant={active ? 'primary' : 'ghost'}
                  onPress={() => setRange(r)}
                >
                  {q.label}
                  {active ? <span className="sr-only"> (selected)</span> : null}
                </Button>
              );
            })}
          </div>
        </Card>

        {journal.error ? <Banner kind="danger">{errorMessage(journal.error)}</Banner> : null}
        {!data ? (
          <Loading label="Reading the journal…" />
        ) : (
          <>
            {data.truncated ? (
              <Banner kind="warn">
                There are more entries than are shown here, so this is the newest{' '}
                {data.items.length}. Narrow the dates, or pick an account or a source.
              </Banner>
            ) : null}
            {data.items.length === 0 ? (
              <Empty
                title="No entries"
                hint="Nothing was posted to the books in these dates, with these filters."
              />
            ) : (
              <Card padded={false}>
                <Table caption="Journal">
                  <thead>
                    <tr>
                      <th scope="col" className={TH}>
                        Date
                      </th>
                      <th scope="col" className={TH}>
                        What happened
                      </th>
                      <th scope="col" className={TH}>
                        Account
                      </th>
                      <th scope="col" className={`${TH} text-right`}>
                        Debit
                      </th>
                      <th scope="col" className={`${TH} text-right`}>
                        Credit
                      </th>
                    </tr>
                  </thead>
                  {data.items.map((e) => (
                    <tbody key={e.id} className="border-t border-line">
                      {e.lines.map((l, i) => (
                        <Fragment key={`${e.id}-${i}`}>
                          <tr className={e.reversed ? 'text-muted' : ''}>
                            {i === 0 ? (
                              <>
                                <td
                                  className={`${TD} align-top whitespace-nowrap`}
                                  rowSpan={e.lines.length}
                                >
                                  {e.date}
                                </td>
                                <th
                                  scope="rowgroup"
                                  className={`${TD} align-top font-semibold text-ink`}
                                  rowSpan={e.lines.length}
                                >
                                  {e.memo}
                                  <span className="mt-1 flex flex-wrap items-center gap-1.5 text-xs font-normal">
                                    <Tag kind="info">{sourceLabel(e.source_type)}</Tag>
                                    {e.reversal_of ? (
                                      <Tag kind="warn">Cancels an earlier entry</Tag>
                                    ) : null}
                                    {e.reversed ? <Tag kind="danger">Cancelled</Tag> : null}
                                    <span className="text-muted">
                                      {money(e.amount)}
                                      {e.recorded_by ? ` · by ${e.recorded_by}` : ''}
                                    </span>
                                  </span>
                                </th>
                              </>
                            ) : null}
                            <td className={`${TD} ${l.credit !== '0.00' ? 'pl-8' : ''}`}>
                              <span className="font-mono text-xs text-muted">{l.account_code}</span>{' '}
                              {l.account_name}
                            </td>
                            <td className={`${TD} text-right`}>
                              {l.debit === '0.00' ? '' : money(l.debit)}
                            </td>
                            <td className={`${TD} text-right`}>
                              {l.credit === '0.00' ? '' : money(l.credit)}
                            </td>
                          </tr>
                        </Fragment>
                      ))}
                    </tbody>
                  ))}
                </Table>
              </Card>
            )}
          </>
        )}
      </div>
    </>
  );
}
