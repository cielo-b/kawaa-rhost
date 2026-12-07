'use client';

import { Banner, Card, Loading, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import type { BuyerStatement } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { dueText, saleTone } from '@/lib/receivables';
import { useResource } from '@/lib/resource';

const KIND: Record<string, string> = {
  sale: 'Sale',
  payment: 'Payment',
  advance_applied: 'Advance applied',
};

/** One buyer's account: what they were sold, what they paid, and what is still owed, line by line. */
export function Statement({ buyer }: { buyer: string }) {
  const statement = useResource<BuyerStatement | null>(
    () => api.get<BuyerStatement>('/buyers/statement', { buyer }),
    null,
    [buyer],
  );
  const data = statement.value;
  if (statement.error) return <Banner kind="danger">{errorMessage(statement.error)}</Banner>;
  if (!data) return <Loading label="Loading the statement…" />;

  const money = (v: string) => `${formatPrice(v, data.currency)} ${data.currency}`;
  const open = data.sales.filter((s) => s.status !== 'paid');

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-3 sm:grid-cols-4">
        {[
          ['Sold', data.sold],
          ['Paid', data.paid],
          ['Owes', data.owed],
          ['Held in advance', data.advances_held],
        ].map(([label, value]) => (
          <Card key={label}>
            <p className="text-sm font-semibold text-muted">{label}</p>
            <p className="mt-1 text-lg font-bold text-ink">{money(value as string)}</p>
          </Card>
        ))}
      </div>

      {open.length > 0 ? (
        <div>
          <h3 className="mb-2 text-sm font-bold text-ink">Still to be paid</h3>
          <Table caption={`Unpaid sales to ${data.buyer}`}>
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Sale
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Owed
                </th>
                <th scope="col" className={TH}>
                  Due
                </th>
              </tr>
            </thead>
            <tbody>
              {open.map((s) => {
                const due = dueText(s);
                return (
                  <tr key={s.id}>
                    <th scope="row" className={`${TD} font-semibold`}>
                      {s.at.slice(0, 10)}
                      {s.reference ? ` · ${s.reference}` : ''}
                    </th>
                    <td className={`${TD} text-right`}>{money(s.outstanding)}</td>
                    <td className={TD}>
                      {due ? (
                        <Tag kind={due.tone}>{due.text}</Tag>
                      ) : (
                        <Tag kind={saleTone(s.status)}>{s.status}</Tag>
                      )}
                      {s.due_on ? (
                        <span className="ml-2 text-xs text-muted">{s.due_on}</span>
                      ) : null}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </Table>
        </div>
      ) : null}

      <div>
        <h3 className="mb-2 text-sm font-bold text-ink">Every line</h3>
        <Table caption={`Statement for ${data.buyer}`}>
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Date
              </th>
              <th scope="col" className={TH}>
                What
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Sold
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Paid
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Owed after
              </th>
            </tr>
          </thead>
          <tbody>
            {data.lines.map((l, i) => (
              <tr key={`${l.sale_id}-${l.date}-${i}`}>
                <th scope="row" className={`${TD} font-normal whitespace-nowrap`}>
                  {l.date.slice(0, 10)}
                </th>
                <td className={TD}>
                  <span className="font-semibold">{KIND[l.kind] ?? l.kind}</span>
                  <span className="ml-2 text-muted">{l.description}</span>
                  {l.reference ? (
                    <span className="ml-2 text-xs text-muted">{l.reference}</span>
                  ) : null}
                </td>
                <td className={`${TD} text-right`}>{l.debit === '0' ? '' : money(l.debit)}</td>
                <td className={`${TD} text-right`}>{l.credit === '0' ? '' : money(l.credit)}</td>
                <td className={`${TD} text-right font-semibold`}>{money(l.balance)}</td>
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
    </div>
  );
}
