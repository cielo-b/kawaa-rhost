import { Empty } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import type {
  OversightBooks,
  OversightBuyerBook,
  OversightFarmerPay,
  OversightWorkerPay,
} from '@/lib/models';
import { formLabel, kilos, money } from '@/lib/oversight';

import { Section } from './section';
import { Stat } from './stat';

const GRID = 'grid gap-3 sm:grid-cols-2 lg:grid-cols-4';

const since = (date: string | null) => (date ? `Oldest from ${date}` : 'Nothing waiting');

export function FarmerPayments({ pay, currency }: { pay: OversightFarmerPay; currency: string }) {
  return (
    <Section title="Farmer payments">
      <dl className={GRID}>
        <Stat label="Coffee bought" value={money(pay.bought, currency)} />
        <Stat label="Paid for it" value={money(pay.paid, currency)} />
        <Stat
          label="Still owed"
          value={money(pay.owed, currency)}
          hint={since(pay.oldest_owed_on)}
        />
        <Stat label="Farmers waiting" value={String(pay.farmers_owed)} />
        <Stat label="Second payments paid" value={money(pay.second_payments, currency)} />
        {pay.average_prices.map((p) => (
          <Stat
            key={p.coffee_form}
            label={`Average paid, ${formLabel(p.coffee_form).toLowerCase()}`}
            value={`${money(p.price_per_kg, currency)} / kg`}
          />
        ))}
      </dl>
    </Section>
  );
}

export function Workers({ pay, currency }: { pay: OversightWorkerPay; currency: string }) {
  return (
    <Section title="Daily workers">
      <dl className={GRID}>
        <Stat label="Paid" value={money(pay.paid, currency)} />
        <Stat
          label="Still owed"
          value={money(pay.owed, currency)}
          hint={since(pay.oldest_owed_on)}
        />
        <Stat label="Workers waiting" value={String(pay.workers_owed)} />
      </dl>
    </Section>
  );
}

export function Finance({ books, currency }: { books: OversightBooks; currency: string }) {
  const m = (v: string) => money(v, currency);
  return (
    <Section title="Finance">
      <dl className={GRID}>
        <Stat label="Coffee sales" value={m(books.sales_income)} />
        <Stat label="Other income" value={m(books.other_income)} />
        <Stat label="Coffee bought" value={m(books.coffee_bought)} />
        <Stat label="Expenses and costs" value={m(books.costs)} />
        <Stat
          label="Income less spending"
          value={m(books.result)}
          hint="Coffee still in stock is not counted back, so this is not the surplus."
        />
        <Stat label="Cash box" value={m(books.cash)} />
        <Stat label="Bank" value={m(books.bank)} />
        <Stat label="Mobile money" value={m(books.mobile_money)} />
        <Stat label="Loans to repay" value={m(books.loans)} />
        <Stat label="Owed by buyers" value={m(books.owed_by_buyers)} />
      </dl>
      {books.loan_list.length > 0 ? (
        <Table caption="Loans still owed">
          <thead>
            <tr>
              {['Lender', 'Borrowed', 'Still owed', 'Due'].map((h) => (
                <th key={h} scope="col" className={TH}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {books.loan_list.map((l, i) => (
              <tr key={i}>
                <th scope="row" className={`${TD} font-medium`}>
                  {l.lender}
                </th>
                <td className={TD}>{m(l.principal)}</td>
                <td className={TD}>{m(l.outstanding)}</td>
                <td className={`${TD} ${l.overdue ? 'font-bold text-danger' : ''}`}>
                  {l.due_on ?? '—'}
                  {l.overdue ? ' · overdue' : ''}
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      ) : null}
      {books.top_expenses.length === 0 ? (
        <Empty title="No expenses recorded" />
      ) : (
        <Table caption="Top five expenses">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Top five expenses
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Amount
              </th>
            </tr>
          </thead>
          <tbody>
            {books.top_expenses.map((e) => (
              <tr key={e.category}>
                <th scope="row" className={`${TD} font-medium`}>
                  {e.category}
                </th>
                <td className={`${TD} text-right`}>{m(e.amount)}</td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </Section>
  );
}

export function Buyers({ book, currency }: { book: OversightBuyerBook; currency: string }) {
  const m = (v: string) => money(v, currency);
  const { total } = book;
  return (
    <Section title="Buyers">
      <dl className={GRID}>
        <Stat label="Buyers" value={String(book.buyers)} />
        <Stat label="Sold" value={m(total.sold)} hint={kilos(total.kg)} />
        <Stat label="Still owed" value={m(total.owed)} hint={`${m(total.overdue)} overdue`} />
        <Stat label="Advances held" value={m(total.advances_held)} />
      </dl>
      {book.items.length > 0 ? (
        <Table caption="Buyers">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Buyer
              </th>
              {['Kg', 'Sold', 'Paid', 'Owed', 'Overdue', 'Advances'].map((h) => (
                <th key={h} scope="col" className={`${TH} text-right`}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {book.items.map((b) => (
              <tr key={b.buyer}>
                <th scope="row" className={`${TD} font-medium`}>
                  {b.buyer || 'Not named'}
                </th>
                <td className={`${TD} text-right`}>{kilos(b.kg)}</td>
                {[b.sold, b.paid, b.owed, b.overdue, b.advances_held].map((v, i) => (
                  <td key={i} className={`${TD} text-right`}>
                    {m(v)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </Table>
      ) : null}
    </Section>
  );
}
