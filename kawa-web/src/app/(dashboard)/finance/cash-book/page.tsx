'use client';

import { useState } from 'react';

import { BuyerPayment } from './buyer-payment';
import { RecordExpense } from '../expenses/record-form';
import { GiveCash } from './give-cash';
import { PayWorker } from './pay-worker';

import { Guard } from '@/components/guards';
import { SlipButton } from '@/components/slip-button';
import { SlipsDialog } from '@/components/slips-dialog';
import { SlipPicker } from '@/components/ui/slip-picker';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Modal } from '@/components/ui/modal';
import { Select } from '@/components/ui/select';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { progressText, voteDone } from '@/lib/approvals';
import { canAttachTo, ownerForSource } from '@/lib/attachments';
import {
  canDecide,
  groupPurposes,
  purposesFor,
  sourceLabel,
  type Direction,
} from '@/lib/cash-book';
import { lastDays } from '@/lib/datetime';
import { pattern, required, useForm } from '@/lib/form';
import {
  CASH_BOOK_ACCOUNTS,
  CASH_BOOK_VIEWS,
  labelFor,
  type CashBookAccount,
  type CashBookView,
  type CashBookEntry,
  type CashBookPurpose,
  type CashBookStatement,
} from '@/lib/models';
import { AMOUNT_PATTERN, amountString, formatPrice, parseSignedAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import type { AttachmentOwnerType } from '@/lib/models';
import { useResource } from '@/lib/resource';
import { CallApprovers } from '@/components/call-approvers';
import { useSession } from '@/lib/session';
import { sendSlip } from '@/lib/slip-upload';
import { useSlipCounts } from '@/lib/use-slip-counts';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

export default function CashBookPage() {
  return (
    <Guard orgWide permissions={['cashbook.view', 'cashbook.record']}>
      <CashBook />
    </Guard>
  );
}

/**
 * The one place to record cash coming in and going out, and to see all of it.
 *
 * Whatever has no workflow of its own is recorded here with its reason: a grant, a loan, a bank
 * deposit, a cash purchase, paying a supplier. Money that moved through the rest of the system (a
 * buyer's payment, daily labour, an agent's float) is on the statement too, marked with where it
 * came from, so there is one picture of the cash. Cash out above the approval limit waits for
 * somebody else; a mistake is cancelled with a reason and shows with its reversal.
 */
interface ReasonOption {
  label: string;
  hint: string;
  go: () => void;
}

function CashBook() {
  const user = useSession();
  // Opens on everything together, so money recorded to any account is in view.
  const [view, setView] = useState<CashBookView>('all');
  const [range, setRange] = useState(() => lastDays(30));
  const [recording, setRecording] = useState<Direction | null>(null);
  const [choosing, setChoosing] = useState<Direction | null>(null);
  const [giving, setGiving] = useState(false);
  const [spending, setSpending] = useState(false);
  const [slips, setSlips] = useState<{
    type: AttachmentOwnerType;
    id: string;
    title: string;
  } | null>(null);
  const [payingWorker, setPayingWorker] = useState(false);
  const [buyerPaying, setBuyerPaying] = useState(false);
  const closeBuyerPayment = () => {
    setBuyerPaying(false);
    setFailure('');
  };
  const closeRecording = () => {
    setRecording(null);
    setFailure('');
  };
  const [deciding, setDeciding] = useState<{
    id: string;
    what: 'approve' | 'reject' | 'cancel';
  } | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState('');

  const statement = useResource<CashBookStatement | null>(
    () =>
      api.get<CashBookStatement>('/cashbook', { account: view, from: range.from, to: range.to }),
    null,
    [view, range.from, range.to],
  );
  const waiting = useResource<CashBookEntry[]>(
    () =>
      api.items<CashBookEntry>('/cashbook/entries', {
        status: 'pending',
        from: lastDays(365).from,
        to: lastDays(1).to,
      }),
    [],
    [],
  );
  const purposes = useResource<CashBookPurpose[]>(
    () => api.items<CashBookPurpose>('/cashbook/purposes'),
    [],
    [],
  );

  const canRecord = user.can('cashbook.record');
  const canRecordExpense = user.can('expense.record');
  const canIssue = user.can('cash.float.issue');
  const canTakeFromBuyers = user.can('stock.payment.record');
  /** Some may have been paid before it was closed, so the books are read again. */
  const closeWorkers = () => {
    setPayingWorker(false);
    reloadAll();
  };
  const canPayWorkers = user.can('labour.pay');

  // Everything that moves money is one of two buttons; what it is for is chosen next, so the same
  // few words are not repeated across five buttons.
  const inOptions: ReasonOption[] = [
    ...(canTakeFromBuyers
      ? [
          {
            label: 'A buyer paid us',
            hint: 'For coffee sold, or in advance before there is a priced sale.',
            go: () => setBuyerPaying(true),
          },
        ]
      : []),
    ...(canRecord
      ? [
          {
            label: 'Something else came in',
            hint: 'A grant, a loan, capital or any other income.',
            go: () => setRecording('in' as Direction),
          },
        ]
      : []),
  ];
  const outOptions: ReasonOption[] = [
    ...(canRecordExpense
      ? [
          {
            label: 'We spent it',
            hint: 'Fuel, transport, rent, supplies or any other expense. It is recorded as an expense.',
            go: () => setSpending(true),
          },
        ]
      : []),
    ...(canRecord
      ? [
          {
            label: 'Another payment',
            hint: 'Repaying a loan, a bank deposit, moving money between accounts or paying a supplier.',
            go: () => setRecording('out' as Direction),
          },
        ]
      : []),
    ...(canPayWorkers
      ? [
          {
            label: 'Paying daily workers',
            hint: 'What a worker is owed for the days worked.',
            go: () => setPayingWorker(true),
          },
        ]
      : []),
    ...(canIssue
      ? [
          {
            label: 'Cash for an agent',
            hint: 'Float to buy coffee with. It stays ours until the agent accounts for it.',
            go: () => setGiving(true),
          },
        ]
      : []),
  ];
  const start = (direction: Direction) => {
    setDone('');
    setFailure('');
    const options = direction === 'in' ? inOptions : outOptions;
    if (options.length === 1) options[0]?.go();
    else setChoosing(direction);
  };
  const canApprove = user.can('expense.approve');
  const data = statement.value;

  // Which movements have a slip, so the rows can say so without opening each one.
  const slipRecords = [
    ...(data?.lines ?? []).flatMap((l) => {
      const type = ownerForSource(l.source_type);
      return type ? [{ type, id: l.source_id }] : [];
    }),
    ...waiting.value.map((x) => ({ type: 'cash_book_entry' as const, id: x.id })),
  ];
  const slipCounts = useSlipCounts(slipRecords);
  const slipsButton = (type: AttachmentOwnerType, id: string, title: string) => (
    <SlipButton
      count={slipCounts.value[id] ?? 0}
      canAttach={canAttachTo(type, user)}
      title={title}
      onPress={() => setSlips({ type, id, title })}
    />
  );
  const currency = data?.currency ?? 'RWF';
  const money = (v: string) => formatPrice(v, currency);
  const reloadAll = () => {
    statement.reload();
    waiting.reload();
  };

  const decide = async (id: string, what: 'approve' | 'reject' | 'cancel', reason: string) => {
    setBusy(true);
    setFailure('');
    setDone('');
    try {
      if (what === 'cancel') await api.post(`/cashbook/entries/${id}/cancel`, { reason });
      else {
        const r = await api.post<CashBookEntry>(`/cashbook/entries/${id}/decision`, {
          decision: what,
          ...(reason ? { reason } : {}),
        });
        if (what === 'approve' && r.status === 'pending') setDone(voteDone(r.approval));
      }
      setDeciding(null);
      reloadAll();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title="Cash book"
        subtitle="Every movement of cash, bank and mobile money, with the reason. Record anything that comes in or goes out here."
      >
        {inOptions.length > 0 || outOptions.length > 0 ? (
          <div className="flex flex-wrap gap-2">
            {inOptions.length > 0 ? <Button onPress={() => start('in')}>Money in</Button> : null}
            {outOptions.length > 0 ? (
              <Button variant="secondary" onPress={() => start('out')}>
                Money out
              </Button>
            ) : null}
          </div>
        ) : null}
      </PageHeader>

      {done ? <Banner kind="ok">{done}</Banner> : null}
      {failure ? <Banner kind="danger">{failure}</Banner> : null}

      {recording ? (
        <Modal
          label={recording === 'in' ? 'Cash in' : 'Cash out'}
          error={failure}
          onClose={closeRecording}
        >
          <EntryForm
            key={recording}
            direction={recording}
            account={view === 'all' ? 'cash' : view}
            purposes={purposes.value}
            onClose={closeRecording}
            onFailure={setFailure}
            onRecorded={(x, slipWarning) => {
              setRecording(null);
              setFailure('');
              const where = labelFor(CASH_BOOK_ACCOUNTS, x.money_account);
              setDone(
                (x.status === 'approved'
                  ? `Recorded in ${where} and posted to the books.`
                  : `Recorded against ${where}. It is cash out above the approval limit, so somebody else has to approve it before it counts.`) +
                  (slipWarning
                    ? ` The slip was not attached (${slipWarning}); open the entry and attach it again.`
                    : ''),
              );
              // Show where it went: another account's statement, or dates it falls outside, would not
              // have it, and the entry would look as if it had not been recorded.
              if (view !== 'all' && view !== x.money_account) setView(x.money_account);
              if (x.entry_on < range.from) setRange({ ...range, from: x.entry_on });
              if (x.entry_on > range.to) setRange({ ...range, to: x.entry_on });
              reloadAll();
            }}
          />
        </Modal>
      ) : null}

      {spending ? (
        <Modal
          label="Record an expense"
          error={failure}
          onClose={() => {
            setSpending(false);
            setFailure('');
          }}
        >
          <RecordExpense
            onClose={() => {
              setSpending(false);
              setFailure('');
            }}
            onFailure={setFailure}
            onRecorded={(x, slipWarning) => {
              setSpending(false);
              setFailure('');
              setDone(
                (x.status === 'approved'
                  ? 'Recorded as an expense and posted to the books. It is on the Expenses page.'
                  : 'Recorded as an expense. It is waiting for somebody else to approve it, and then it reaches the books. It is on the Expenses page.') +
                  (slipWarning
                    ? ` The slip was not attached (${slipWarning}); open the expense and attach it again.`
                    : ''),
              );
              reloadAll();
            }}
          />
        </Modal>
      ) : null}

      {buyerPaying ? (
        <Modal label="Payment from a buyer" size="md" error={failure} onClose={closeBuyerPayment}>
          <BuyerPayment
            onClose={closeBuyerPayment}
            onFailure={setFailure}
            onDone={(message) => {
              setBuyerPaying(false);
              setFailure('');
              setDone(message);
              reloadAll();
            }}
          />
        </Modal>
      ) : null}

      {choosing ? (
        <Modal
          label={choosing === 'in' ? 'Money in' : 'Money out'}
          size="md"
          onClose={() => setChoosing(null)}
        >
          <section className="flex flex-col gap-3 p-5">
            <h2 className="text-base font-bold text-ink">
              {choosing === 'in'
                ? 'What is the money coming in for?'
                : 'What is the money going out for?'}
            </h2>
            <ul className="flex flex-col gap-2">
              {(choosing === 'in' ? inOptions : outOptions).map((o) => (
                <li key={o.label}>
                  <button
                    type="button"
                    onClick={() => {
                      setChoosing(null);
                      o.go();
                    }}
                    className="w-full rounded-field border border-line bg-white px-4 py-3 text-left hover:border-brand hover:bg-brand-soft focus-visible:outline-2 focus-visible:outline-brand"
                  >
                    <span className="block font-semibold text-ink">{o.label}</span>
                    <span className="block text-sm text-muted">{o.hint}</span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        </Modal>
      ) : null}

      {slips ? (
        <SlipsDialog
          ownerType={slips.type}
          ownerId={slips.id}
          title={slips.title}
          canAttach={canAttachTo(slips.type, user)}
          onChanged={slipCounts.reload}
          onClose={() => setSlips(null)}
        />
      ) : null}

      {payingWorker ? (
        <Modal label="Pay daily workers" size="md" onClose={closeWorkers}>
          <PayWorker
            onClose={closeWorkers}
            onDone={(message) => {
              setPayingWorker(false);
              setDone(message);
              reloadAll();
            }}
          />
        </Modal>
      ) : null}

      {giving ? (
        <Modal label="Cash for an agent" size="md" onClose={() => setGiving(false)}>
          <GiveCash
            onClose={() => setGiving(false)}
            onDone={(message) => {
              setGiving(false);
              setDone(message);
              reloadAll();
            }}
          />
        </Modal>
      ) : null}

      {data ? (
        <div className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {[
            {
              key: 'all' as CashBookView,
              name: 'All accounts',
              balance: amountString(
                data.balances.reduce((sum, b) => sum + (parseSignedAmount(b.balance) ?? 0), 0),
              ),
            },
            ...data.balances.map((b) => ({
              key: b.money_account as CashBookView,
              name: b.name,
              balance: b.balance,
            })),
          ].map((b) => (
            <button
              key={b.key}
              type="button"
              onClick={() => setView(b.key)}
              aria-pressed={view === b.key}
              className={`rounded-card border p-4 text-left ${
                view === b.key ? 'border-brand bg-brand-soft' : 'border-line bg-white'
              }`}
            >
              <span className="block text-sm font-semibold text-muted">{b.name}</span>
              <span className="mt-1 block text-2xl font-bold text-ink">{money(b.balance)}</span>
              <span className="text-xs text-muted">{currency} now</span>
            </button>
          ))}
        </div>
      ) : null}

      {waiting.value.length > 0 ? (
        <div className="mt-5">
          <Card heading="Waiting for approval">
            <Table caption="Cash out waiting for approval">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Date
                  </th>
                  <th scope="col" className={TH}>
                    Reason
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Amount
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {waiting.value.map((x) => {
                  const can = canDecide(x, { id: user.user?.id ?? null, canApprove });
                  return (
                    <tr key={x.id}>
                      <td className={TD}>{x.entry_on}</td>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {x.reason}
                        <span className="block text-xs font-normal text-muted">
                          {labelFor(CASH_BOOK_ACCOUNTS, x.money_account)} → {x.purpose_name} · by{' '}
                          {x.recorded_by ?? '—'}
                        </span>
                        {progressText(x.approval) ? (
                          <span className="block text-xs font-normal text-muted">
                            {progressText(x.approval)}
                          </span>
                        ) : null}
                        {x.approval ? (
                          <CallApprovers
                            people={x.approval.approvers}
                            userId={user.user?.id ?? null}
                          />
                        ) : null}
                        {can.decide && can.ownReason ? (
                          <span className="block text-xs font-normal text-muted">
                            {can.ownReason}
                          </span>
                        ) : null}
                      </th>
                      <td className={`${TD} text-right font-semibold text-ink`}>
                        {money(x.amount)}
                      </td>
                      <td className={`${TD} whitespace-nowrap`}>
                        {can.approve ? (
                          <Button
                            variant="ghost"
                            onPress={() => setDeciding({ id: x.id, what: 'approve' })}
                          >
                            Approve<span className="sr-only"> {x.reason}</span>
                          </Button>
                        ) : null}
                        {can.reject ? (
                          <Button
                            variant="ghost"
                            onPress={() => setDeciding({ id: x.id, what: 'reject' })}
                          >
                            Reject<span className="sr-only"> {x.reason}</span>
                          </Button>
                        ) : null}
                        {!can.decide ? (
                          <span className="text-xs text-muted">{can.ownReason ?? 'Waiting'}</span>
                        ) : null}
                        {slipsButton('cash_book_entry', x.id, x.reason)}
                        {canApprove ? (
                          <Button
                            variant="ghost"
                            onPress={() => setDeciding({ id: x.id, what: 'cancel' })}
                          >
                            Cancel<span className="sr-only"> {x.reason}</span>
                          </Button>
                        ) : null}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          </Card>
        </div>
      ) : null}

      {deciding ? (
        <div className="mt-5">
          <Confirm
            title={
              deciding.what === 'approve'
                ? 'Approve this cash out?'
                : deciding.what === 'reject'
                  ? 'Reject this cash out?'
                  : 'Cancel this entry?'
            }
            detail={
              deciding.what === 'approve'
                ? 'It is posted to the books now.'
                : deciding.what === 'reject'
                  ? 'It is not posted. The person who recorded it sees why.'
                  : 'If it was already posted, the statement shows the entry and its reversal. Nothing is deleted.'
            }
            confirmLabel={
              deciding.what === 'approve'
                ? 'Approve'
                : deciding.what === 'reject'
                  ? 'Reject'
                  : 'Cancel entry'
            }
            reasonLabel={deciding.what === 'approve' ? undefined : 'Why'}
            danger={deciding.what !== 'approve'}
            busy={busy}
            onConfirm={(reason) => decide(deciding.id, deciding.what, reason)}
            onCancel={() => setDeciding(null)}
          />
        </div>
      ) : null}

      <div className="mt-5 flex flex-col gap-5">
        <Card>
          <div className="flex flex-wrap items-end gap-3">
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Account
              <Select
                value={view}
                className={FILTER_CLASS}
                onChange={(v) => setView(v as CashBookView)}
                options={CASH_BOOK_VIEWS}
              />
            </label>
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

        {statement.error ? (
          <Banner kind="danger">{errorMessage(statement.error)}</Banner>
        ) : !data ? (
          <Loading label="Loading the cash book…" />
        ) : (
          <>
            <div className="grid gap-4 sm:grid-cols-4">
              {[
                ['Opening', data.opening],
                ['In', data.total_in],
                ['Out', data.total_out],
                ['Closing', data.closing],
              ].map(([label, value]) => (
                <Card key={label}>
                  <p className="text-sm font-semibold text-muted">{label}</p>
                  <p className="mt-1 text-xl font-bold text-ink">{money(value ?? '0')}</p>
                </Card>
              ))}
            </div>
            {data.lines.length === 0 ? (
              <Empty
                title="No movements"
                hint="Nothing went in or out in these dates. Widen the dates, or look at another account."
              />
            ) : (
              <Card padded={false}>
                <Table caption={`${labelFor(CASH_BOOK_VIEWS, view)} statement`}>
                  <thead>
                    <tr>
                      <th scope="col" className={TH}>
                        Date
                      </th>
                      <th scope="col" className={TH}>
                        Reason
                      </th>
                      {view === 'all' ? (
                        <th scope="col" className={TH}>
                          Account
                        </th>
                      ) : null}
                      <th scope="col" className={TH}>
                        From
                      </th>
                      <th scope="col" className={`${TH} text-right`}>
                        In
                      </th>
                      <th scope="col" className={`${TH} text-right`}>
                        Out
                      </th>
                      <th scope="col" className={`${TH} text-right`}>
                        Balance
                      </th>
                      <th scope="col" className={TH}>
                        Slip
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.lines.map((l, i) => (
                      <tr key={`${l.entry_id}-${i}`}>
                        <td className={TD}>{l.date}</td>
                        <th scope="row" className={`${TD} font-semibold text-ink`}>
                          {l.memo}
                        </th>
                        {view === 'all' ? (
                          <td className={TD}>{labelFor(CASH_BOOK_ACCOUNTS, l.money_account)}</td>
                        ) : null}
                        <td className={TD}>
                          <Tag kind="info">{sourceLabel(l.source_type)}</Tag>
                        </td>
                        <td className={`${TD} text-right`}>{l.in === '0.00' ? '' : money(l.in)}</td>
                        <td className={`${TD} text-right`}>
                          {l.out === '0.00' ? '' : money(l.out)}
                        </td>
                        <td className={`${TD} text-right font-semibold text-ink`}>
                          {money(l.balance)}
                        </td>
                        <td className={`${TD} whitespace-nowrap`}>
                          {(() => {
                            const type = ownerForSource(l.source_type);
                            return type ? slipsButton(type, l.source_id, l.memo) : null;
                          })()}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </Table>
              </Card>
            )}
          </>
        )}
      </div>
    </>
  );
}

/**
 * One cash in or cash out. It holds a client id for as long as the form is open, so pressing the
 * button twice, or again after a dropped connection, records it once.
 */
function EntryForm({
  direction,
  account,
  purposes,
  onClose,
  onRecorded,
  onFailure,
}: {
  direction: Direction;
  account: CashBookAccount;
  purposes: CashBookPurpose[];
  onClose: () => void;
  onRecorded: (x: CashBookEntry, slipWarning?: string) => void;
  onFailure: (message: string) => void;
}) {
  const [entryId] = useState(() => crypto.randomUUID());
  const [slip, setSlip] = useState<File | null>(null);
  const form = useForm({
    initial: {
      money_account: account,
      purpose: '',
      amount: '',
      entry_on: new Date().toISOString().slice(0, 10),
      reason: '',
      reference: '',
    },
    rules: {
      money_account: [required('Which account?')],
      purpose: [required('Choose what it is for.')],
      amount: [required('How much?'), pattern(AMOUNT_PATTERN, 'Use digits, e.g. 50000.')],
      entry_on: [required('When?')],
      reason: [required('Say what the money was for.')],
    },
    onSubmit: async (v) => {
      onFailure('');
      try {
        const x = await api.post<CashBookEntry>('/cashbook/entries', {
          id: entryId,
          direction,
          money_account: v.money_account,
          purpose_id: v.purpose,
          amount: v.amount.trim(),
          entry_on: v.entry_on,
          reason: v.reason.trim(),
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
        });
        // The entry is saved whatever happens to the file, so a failed upload is told, not thrown.
        const why = await sendSlip('cash_book_entry', entryId, slip);
        onRecorded(x, why ?? undefined);
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  const chosen = form.field('money_account').value as CashBookAccount;
  const groups = groupPurposes(purposesFor(direction, chosen, purposes));

  return (
    <Card heading={direction === 'in' ? 'Cash in' : 'Cash out'}>
      <form onSubmit={form.submit} className="flex max-w-3xl flex-col gap-4" noValidate>
        {direction === 'in' ? (
          <p className="text-sm text-muted">
            Money from a buyer, for coffee you sold or in advance? Use{' '}
            <strong>Payment from a buyer</strong> instead, so the sale shows as paid and the advance
            is held for them.
          </p>
        ) : null}
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            field={form.field('money_account')}
            label={direction === 'in' ? 'Received into' : 'Paid from'}
            options={CASH_BOOK_ACCOUNTS}
          />
          <SelectField
            field={form.field('purpose')}
            label={direction === 'in' ? 'What it is' : 'What it is for'}
            placeholder="Choose…"
            groups={groups}
          />
          <TextField field={form.field('amount')} label="Amount" inputMode="decimal" />
          <TextField
            field={form.field('entry_on')}
            label="Date"
            type="date"
            max={new Date().toISOString().slice(0, 10)}
          />
          <TextField
            field={form.field('reason')}
            label="Reason"
            hint="Say what the money was for, so anybody reading the books understands it."
          />
          <TextField
            field={form.field('reference')}
            label="Reference"
            hint="Voucher, invoice or transaction number."
          />
        </div>
        <SlipPicker file={slip} onChange={setSlip} />
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            {direction === 'in' ? 'Record cash in' : 'Record cash out'}
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
