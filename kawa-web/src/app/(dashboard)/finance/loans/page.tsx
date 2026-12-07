'use client';

import { useState } from 'react';

import { CancelModal } from '@/components/cancel-modal';
import { Guard } from '@/components/guards';
import { RecordLoan, RepayLoan } from '@/components/loans/loan-modals';
import { Stat } from '@/components/oversight/stat';
import { Button } from '@/components/ui/button';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { LOAN_STATUS, loanTotals } from '@/lib/loans';
import type { Loan } from '@/lib/models';
import { money } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function LoansPage() {
  return (
    <Guard orgWide permissions={['loan.view', 'loan.record']}>
      <Loans />
    </Guard>
  );
}

type Open =
  | { form: 'record' }
  | { form: 'repay'; loan: Loan }
  | { form: 'cancel'; title: string; detail: string; path: string }
  | null;

const TONE: Record<string, 'info' | 'danger' | 'ok' | 'warn'> = {
  open: 'info',
  overdue: 'danger',
  repaid: 'ok',
  cancelled: 'warn',
};

/** What the cooperative has borrowed, from whom, and what it has paid back. */
function Loans() {
  const { can } = useSession();
  const mayRecord = can('loan.record');
  const [open, setOpen] = useState<Open>(null);
  const loans = useResource<Loan[]>(() => api.items<Loan>('/loans'), [], []);
  const close = () => setOpen(null);
  const saved = () => {
    close();
    loans.reload();
  };
  const totals = loanTotals(loans.value);
  const currency = loans.value[0]?.currency ?? '';

  return (
    <>
      <PageHeader
        title="Loans"
        subtitle="What has been borrowed and paid back. Money recorded here goes into the books."
      >
        {mayRecord ? (
          <Button onPress={() => setOpen({ form: 'record' })}>Record a loan</Button>
        ) : null}
      </PageHeader>
      {loans.isLoading ? (
        <Loading />
      ) : loans.error ? (
        <Banner kind="danger">{errorMessage(loans.error)}</Banner>
      ) : loans.value.length === 0 ? (
        <Empty title="No loans recorded" />
      ) : (
        <div className="flex flex-col gap-5">
          <dl className="grid gap-3 sm:grid-cols-2">
            <Stat label="Still to repay" value={money(String(totals.owed), currency)} />
            <Stat label="Overdue" value={money(String(totals.overdue), currency)} />
          </dl>
          {loans.value.map((l) => {
            const m = (v: string) => money(v, l.currency);
            const live = l.repayments.filter((r) => !r.voided_at);
            return (
              <section
                key={l.id}
                aria-label={`Loan from ${l.lender}`}
                className="flex flex-col gap-3 rounded-card border border-line bg-white p-4"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div>
                    <h2 className="font-bold text-ink">{l.lender}</h2>
                    <p className="text-sm text-muted">
                      Received {l.received_on}
                      {l.due_on ? ` · due ${l.due_on}` : ''}
                      {l.interest_percent ? ` · ${Number(l.interest_percent)}% a year` : ''}
                      {l.reference ? ` · ${l.reference}` : ''}
                    </p>
                    {l.cancel_reason ? (
                      <p className="text-sm text-muted">Cancelled: {l.cancel_reason}</p>
                    ) : null}
                  </div>
                  <Tag kind={TONE[l.status] ?? 'info'}>{LOAN_STATUS[l.status] ?? l.status}</Tag>
                </div>
                <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <Stat label="Borrowed" value={m(l.principal)} />
                  <Stat label="Repaid" value={m(l.repaid)} />
                  <Stat label="Interest paid" value={m(l.interest_paid)} />
                  <Stat label="Still owed" value={m(l.outstanding)} />
                </dl>
                {l.repayments.length > 0 ? (
                  <Table caption={`Repayments to ${l.lender}`}>
                    <thead>
                      <tr>
                        {['Paid on', 'Of the loan', 'Interest', 'How', ''].map((h, i) => (
                          <th key={i} scope="col" className={TH}>
                            {h || <span className="sr-only">Actions</span>}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {l.repayments.map((r) => (
                        <tr key={r.id} className={r.voided_at ? 'text-muted line-through' : ''}>
                          <th scope="row" className={`${TD} font-medium`}>
                            {r.paid_on}
                          </th>
                          <td className={TD}>{m(r.principal)}</td>
                          <td className={TD}>{m(r.interest)}</td>
                          <td className={TD}>
                            {r.method.replace('_', ' ')}
                            {r.reference ? ` · ${r.reference}` : ''}
                          </td>
                          <td className={`${TD} text-right`}>
                            {mayRecord && !r.voided_at ? (
                              <Button
                                size="sm"
                                variant="ghost"
                                onPress={() =>
                                  setOpen({
                                    form: 'cancel',
                                    title: 'Cancel this repayment',
                                    detail: 'The money is owed again and the books are put back.',
                                    path: `/loan-repayments/${r.id}/void`,
                                  })
                                }
                              >
                                Cancel<span className="sr-only"> repayment of {r.paid_on}</span>
                              </Button>
                            ) : null}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </Table>
                ) : null}
                {mayRecord && l.status !== 'cancelled' ? (
                  <div className="flex flex-wrap gap-2">
                    {l.status !== 'repaid' ? (
                      <Button size="sm" onPress={() => setOpen({ form: 'repay', loan: l })}>
                        Record a repayment
                      </Button>
                    ) : null}
                    {live.length === 0 ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        onPress={() =>
                          setOpen({
                            form: 'cancel',
                            title: `Cancel the loan from ${l.lender}`,
                            detail: 'It leaves the register’s totals and the books.',
                            path: `/loans/${l.id}/cancel`,
                          })
                        }
                      >
                        Cancel this loan
                      </Button>
                    ) : null}
                  </div>
                ) : null}
              </section>
            );
          })}
        </div>
      )}
      {open?.form === 'record' ? <RecordLoan onClose={close} onSaved={saved} /> : null}
      {open?.form === 'repay' ? (
        <RepayLoan loan={open.loan} onClose={close} onSaved={saved} />
      ) : null}
      {open?.form === 'cancel' ? (
        <CancelModal
          title={open.title}
          detail={open.detail}
          path={open.path}
          onClose={close}
          onDone={saved}
        />
      ) : null}
    </>
  );
}
