'use client';

import { useState } from 'react';

import { RecordForm } from './record-form';

import { Guard } from '@/components/guards';
import { SlipButton } from '@/components/slip-button';
import { SlipsDialog } from '@/components/slips-dialog';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Modal } from '@/components/ui/modal';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { progressText, voteDone } from '@/lib/approvals';
import { canAttachTo } from '@/lib/attachments';
import { lastDays } from '@/lib/datetime';
import { approvedTotal, expenseActions, expenseTone } from '@/lib/expenses';
import {
  EXPENSE_PAID_FROM,
  EXPENSE_STATUSES,
  labelFor,
  type Expense,
  type ExpenseCategory,
  type ExpenseSettings,
  type Facility,
} from '@/lib/models';
import { formatAmount, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { CallApprovers } from '@/components/call-approvers';
import { useSession } from '@/lib/session';
import { useSlipCounts } from '@/lib/use-slip-counts';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

export default function ExpensesPage() {
  return (
    <Guard permissions={['expense.view', 'expense.record', 'expense.approve']}>
      <Expenses />
    </Guard>
  );
}

/**
 * What the cooperative spends. Anybody with the expense role records one; the limit the
 * director set decides whether it is approved at once or waits for somebody else. Only an
 * approved expense reaches the books, and a mistake is cancelled with a reason rather than
 * deleted.
 */
function Expenses() {
  const user = useSession();
  const [range, setRange] = useState(() => lastDays(30));
  const [status, setStatus] = useState('');
  const [recording, setRecording] = useState(false);
  const closeRecording = () => {
    setRecording(false);
    setFailure('');
  };
  const [deciding, setDeciding] = useState<{
    id: string;
    what: 'approve' | 'reject' | 'cancel';
  } | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState('');
  const [slips, setSlips] = useState<{ id: string; title: string } | null>(null);

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const categories = useResource<ExpenseCategory[]>(
    () => api.items<ExpenseCategory>('/expense-categories'),
    [],
    [],
  );
  const settings = useResource<ExpenseSettings | null>(
    () => api.get<ExpenseSettings>('/expense-settings'),
    null,
    [],
  );
  const expenses = useResource<Expense[]>(
    () =>
      api.items<Expense>('/expenses', {
        from: range.from,
        to: range.to,
        ...(status ? { status } : {}),
      }),
    [],
    [range.from, range.to, status],
  );

  const slipCounts = useSlipCounts(
    expenses.value.map((x) => ({ type: 'expense' as const, id: x.id })),
  );
  const grant = user.me?.permissions.find((p) => p.code === 'expense.record');
  const canApprove = user.can('expense.approve');
  const sites = facilities.value.filter((f) => user.can('expense.record', f.id));
  const siteName = (id: string | null) =>
    id === null
      ? 'Whole cooperative'
      : (facilities.value.find((f) => f.id === id)?.name ?? 'Unknown site');
  const currency = settings.value?.currency ?? 'RWF';
  const waiting = expenses.value.filter((e) => e.status === 'pending').length;

  const decide = async (id: string, what: 'approve' | 'reject' | 'cancel', reason: string) => {
    setBusy(true);
    setFailure('');
    setDone('');
    try {
      if (what === 'cancel') await api.post(`/expenses/${id}/cancel`, { reason });
      else {
        const r = await api.post<Expense>(`/expenses/${id}/decision`, {
          decision: what,
          ...(reason ? { reason } : {}),
        });
        if (what === 'approve' && r.status === 'pending') setDone(voteDone(r.approval));
      }
      setDeciding(null);
      expenses.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title="Expenses"
        subtitle="What the cooperative spends. Small ones are approved when they are recorded; larger ones wait for somebody else."
      >
        {user.can('expense.record') ? (
          <Button
            onPress={() => {
              setDone('');
              setFailure('');
              setRecording(true);
            }}
          >
            Record an expense
          </Button>
        ) : null}
      </PageHeader>

      {settings.value ? (
        <Banner kind="info">
          {settings.value.approval_limit === null
            ? 'Every expense needs approval.'
            : `Expenses up to ${formatPrice(settings.value.approval_limit, currency)} ${currency} are approved when recorded; larger ones need approval.`}
          {user.can('expense.manage') ? ' The limit is set under Expense settings.' : ''}
        </Banner>
      ) : null}

      {done ? <Banner kind="ok">{done}</Banner> : null}
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      {waiting > 0 && canApprove ? (
        <Banner kind="warn">
          {waiting === 1
            ? 'One expense is waiting for approval.'
            : `${waiting} expenses are waiting for approval.`}
        </Banner>
      ) : null}

      {recording ? (
        <Modal label="Record an expense" error={failure} onClose={closeRecording}>
          <RecordForm
            sites={sites}
            wholeCooperative={grant?.all_facilities ?? false}
            categories={categories.value.filter((c) => c.active)}
            onClose={closeRecording}
            onFailure={setFailure}
            onRecorded={(x, slipWarning) => {
              setRecording(false);
              setFailure('');
              setDone(
                (x.status === 'approved'
                  ? 'Recorded and approved: it is within the limit.'
                  : 'Recorded. It is waiting for somebody else to approve it.') +
                  (slipWarning
                    ? ` The slip was not attached (${slipWarning}); open the expense and attach it again.`
                    : ''),
              );
              expenses.reload();
            }}
          />
        </Modal>
      ) : null}

      {slips ? (
        <SlipsDialog
          ownerType="expense"
          ownerId={slips.id}
          title={slips.title}
          canAttach={canAttachTo('expense', user)}
          onChanged={slipCounts.reload}
          onClose={() => setSlips(null)}
        />
      ) : null}

      <div className="mt-5 flex flex-col gap-5">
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
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Showing
              <select
                value={status}
                className={FILTER_CLASS}
                onChange={(e) => setStatus(e.target.value)}
              >
                <option value="">All expenses</option>
                {EXPENSE_STATUSES.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
            <p className="ml-auto text-sm text-muted">
              Approved in these dates:{' '}
              <span className="text-lg font-bold text-ink">
                {formatAmount(approvedTotal(expenses.value), currency)} {currency}
              </span>
            </p>
          </div>
        </Card>

        {expenses.isLoading ? (
          <Loading label="Loading expenses…" />
        ) : expenses.error ? (
          <Banner kind="danger">{errorMessage(expenses.error)}</Banner>
        ) : expenses.value.length === 0 ? (
          <Empty title="No expenses" hint="Nothing was recorded in these dates." />
        ) : (
          <Card padded={false}>
            <Table caption="Expenses">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Date
                  </th>
                  <th scope="col" className={TH}>
                    For
                  </th>
                  <th scope="col" className={TH}>
                    Where
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Amount
                  </th>
                  <th scope="col" className={TH}>
                    Paid from
                  </th>
                  <th scope="col" className={TH}>
                    Status
                  </th>
                  <th scope="col" className={TH}>
                    Slip
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {expenses.value.map((x) => {
                  const act = expenseActions(x, { id: user.user?.id ?? null, canApprove });
                  return (
                    <tr key={x.id}>
                      <td className={TD}>{x.incurred_on}</td>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {x.category_name}
                        <span className="block text-xs font-normal text-muted">
                          {[x.supplier, x.receipt_no, x.note].filter(Boolean).join(' · ') || '—'}
                        </span>
                      </th>
                      <td className={TD}>
                        {siteName(x.facility_id)}
                        <span className="block text-xs text-muted">by {x.recorded_by ?? '—'}</span>
                      </td>
                      <td className={`${TD} text-right font-semibold text-ink`}>
                        {formatPrice(x.amount, x.currency)}
                      </td>
                      <td className={TD}>{labelFor(EXPENSE_PAID_FROM, x.paid_from)}</td>
                      <td className={TD}>
                        <Tag kind={expenseTone(x.status)}>
                          {labelFor(EXPENSE_STATUSES, x.status)}
                        </Tag>
                        {x.decision_reason && x.status !== 'approved' ? (
                          <span className="block text-xs text-muted">{x.decision_reason}</span>
                        ) : null}
                        {progressText(x.approval) ? (
                          <span className="block text-xs text-muted">
                            {progressText(x.approval)}
                          </span>
                        ) : null}
                        {x.approval ? (
                          <CallApprovers
                            people={x.approval.approvers}
                            userId={user.user?.id ?? null}
                          />
                        ) : null}
                        {act.reason ? (
                          <span className="block text-xs text-muted">{act.reason}</span>
                        ) : null}
                      </td>
                      <td className={`${TD} whitespace-nowrap`}>
                        <SlipButton
                          count={slipCounts.value[x.id] ?? 0}
                          canAttach={canAttachTo('expense', user)}
                          title={`${x.category_name} ${formatPrice(x.amount, x.currency)}`}
                          onPress={() =>
                            setSlips({
                              id: x.id,
                              title: `${x.category_name} ${formatPrice(x.amount, x.currency)}`,
                            })
                          }
                        />
                      </td>
                      <td className={`${TD} whitespace-nowrap`}>
                        {act.approve ? (
                          <Button
                            variant="ghost"
                            onPress={() => setDeciding({ id: x.id, what: 'approve' })}
                          >
                            Approve
                            <span className="sr-only">
                              {' '}
                              {x.category_name} {formatPrice(x.amount, x.currency)}
                            </span>
                          </Button>
                        ) : null}
                        {act.reject ? (
                          <Button
                            variant="ghost"
                            onPress={() => setDeciding({ id: x.id, what: 'reject' })}
                          >
                            Reject
                            <span className="sr-only">
                              {' '}
                              {x.category_name} {formatPrice(x.amount, x.currency)}
                            </span>
                          </Button>
                        ) : null}
                        {act.cancel ? (
                          <Button
                            variant="ghost"
                            onPress={() => setDeciding({ id: x.id, what: 'cancel' })}
                          >
                            Cancel
                            <span className="sr-only">
                              {' '}
                              {x.category_name} {formatPrice(x.amount, x.currency)}
                            </span>
                          </Button>
                        ) : null}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          </Card>
        )}

        {deciding ? (
          <Confirm
            title={
              deciding.what === 'approve'
                ? 'Approve this expense?'
                : deciding.what === 'reject'
                  ? 'Reject this expense?'
                  : 'Cancel this expense?'
            }
            detail={
              deciding.what === 'approve'
                ? 'It is posted to the books now.'
                : deciding.what === 'reject'
                  ? 'It is not posted. The person who recorded it sees why.'
                  : 'If it was already posted, the books show the entry and its reversal. Nothing is deleted.'
            }
            confirmLabel={
              deciding.what === 'approve'
                ? 'Approve'
                : deciding.what === 'reject'
                  ? 'Reject'
                  : 'Cancel expense'
            }
            reasonLabel={deciding.what === 'approve' ? undefined : 'Why'}
            danger={deciding.what !== 'approve'}
            busy={busy}
            onConfirm={(reason) => decide(deciding.id, deciding.what, reason)}
            onCancel={() => setDeciding(null)}
          />
        ) : null}
      </div>
    </>
  );
}
