'use client';

import Link from 'next/link';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import type { LedgerBalance } from '@/lib/models';
import { amountString, formatPrice, parseSignedAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

export default function BooksPage() {
  return (
    <Guard orgWide permissions={['ledger.view']}>
      <Books />
    </Guard>
  );
}

/**
 * The trial balance: every account with what was debited and credited in the dates. The two totals
 * are always equal, because the books refuse an entry that does not balance.
 */
function Books() {
  const [range, setRange] = useState(() => lastDays(30));
  const accounts = useResource<LedgerBalance[]>(
    () => api.items<LedgerBalance>('/ledger/trial-balance', { from: range.from, to: range.to }),
    [],
    [range.from, range.to],
  );
  const total = (pick: (a: LedgerBalance) => string) =>
    accounts.value.reduce((sum, a) => sum + (parseSignedAmount(pick(a)) ?? 0), 0);
  const money = (v: string) => formatPrice(v, 'RWF');
  const debits = total((a) => a.debit);
  const credits = total((a) => a.credit);
  const shown = accounts.value.filter((a) => a.active || a.debit !== '0.00' || a.credit !== '0.00');

  return (
    <>
      <PageHeader
        title="Books"
        subtitle="What every account holds on the last date, with what it held before and what moved in the dates. Open an account to see the entries behind it."
      />
      <div className="flex flex-col gap-5">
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
          </div>
        </Card>
        {accounts.error ? <Banner kind="danger">{errorMessage(accounts.error)}</Banner> : null}
        {accounts.isLoading ? (
          <Loading label="Adding up the books…" />
        ) : (
          <Card padded={false}>
            <Table caption="Trial balance">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Code
                  </th>
                  <th scope="col" className={TH}>
                    Account
                  </th>
                  <th scope="col" className={TH}>
                    Type
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Held before
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Debit
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Credit
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Holds on {range.to}
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((a) => (
                  <tr key={a.id}>
                    <td className={`${TD} font-mono text-sm`}>{a.code}</td>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {/* The entries behind the figure, for the same dates. */}
                      <Link
                        href={`/finance/journal?account=${a.id}&from=${range.from}&to=${range.to}`}
                        className="underline decoration-line hover:decoration-brand"
                      >
                        {a.name}
                        <span className="sr-only">: see the entries</span>
                      </Link>
                    </th>
                    <td className={`${TD} capitalize`}>{a.kind}</td>
                    <td className={`${TD} text-right text-muted`}>{money(a.opening)}</td>
                    <td className={`${TD} text-right`}>{money(a.debit)}</td>
                    <td className={`${TD} text-right`}>{money(a.credit)}</td>
                    <td className={`${TD} text-right font-semibold text-ink`}>
                      {money(a.balance)}
                    </td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr>
                  <th scope="row" colSpan={4} className={`${TD} font-bold text-ink`}>
                    Total moved in these dates
                  </th>
                  <td className={`${TD} text-right font-bold text-ink`}>
                    {money(amountString(debits))}
                  </td>
                  <td className={`${TD} text-right font-bold text-ink`}>
                    {money(amountString(credits))}
                  </td>
                  <td className={TD} />
                </tr>
              </tfoot>
            </Table>
          </Card>
        )}
      </div>
    </>
  );
}
