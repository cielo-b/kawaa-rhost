'use client';

import { Fragment, useState } from 'react';

import { AdvanceForm } from './advance-form';

import { SlipButton } from '@/components/slip-button';
import { SlipsDialog } from '@/components/slips-dialog';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Empty, Loading, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { heldTotal } from '@/lib/advances';
import { pattern, required, useForm } from '@/lib/form';
import { ADVANCE_STATUSES, SALE_PAYMENT_METHODS, labelFor, type BuyerAdvance } from '@/lib/models';
import { AMOUNT_PATTERN, amountString, editableAmount, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSlipCounts } from '@/lib/use-slip-counts';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

const tone = (status: BuyerAdvance['status']) =>
  status === 'open' ? 'warn' : status === 'used' ? 'ok' : 'info';

/** The advances from buyers: what is held for each, and recording, refunding and cancelling them. */
export function AdvancesPanel() {
  const user = useSession();
  const [status, setStatus] = useState('');
  const [search, setSearch] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  const [recording, setRecording] = useState(false);
  const [refunding, setRefunding] = useState<BuyerAdvance | null>(null);
  const [cancelling, setCancelling] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState('');
  const [slips, setSlips] = useState<BuyerAdvance | null>(null);

  const advances = useResource<BuyerAdvance[]>(
    () =>
      api.items<BuyerAdvance>('/buyer-advances', {
        ...(status ? { status } : {}),
        ...(search.trim() ? { buyer: search.trim() } : {}),
      }),
    [],
    [status, search],
  );
  const everything = useResource<BuyerAdvance[]>(
    () => api.items<BuyerAdvance>('/buyer-advances', { status: 'open' }),
    [],
    [],
  );
  const slipCounts = useSlipCounts(
    advances.value.map((a) => ({ type: 'buyer_advance' as const, id: a.id })),
  );
  const currency = advances.value[0]?.currency ?? 'RWF';
  const money = (v: string) => `${formatPrice(v, currency)} ${currency}`;
  // The API wants the permission across the whole cooperative, so the buttons ask for the same.
  const canRecord =
    user.me?.permissions.find((p) => p.code === 'stock.payment.record')?.all_facilities ?? false;
  const reload = () => {
    advances.reload();
    everything.reload();
  };

  const cancel = async (id: string, reason: string) => {
    setBusy(true);
    setFailure('');
    try {
      await api.post(`/buyer-advances/${id}/void`, { reason });
      setCancelling(null);
      setDone('The advance was cancelled, and the books show the entry and its reversal.');
      reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-2xl text-sm text-muted">
          Money buyers paid before there was a priced sale. It is held for them until it is applied
          to a sale or given back.
        </p>
        {canRecord ? (
          <Button
            onPress={() => {
              setDone('');
              setFailure('');
              setRecording(true);
            }}
          >
            Record an advance
          </Button>
        ) : null}
      </div>

      {done ? <Banner kind="ok">{done}</Banner> : null}
      {failure && !recording && !refunding ? <Banner kind="danger">{failure}</Banner> : null}

      {recording ? (
        <Modal
          label="Record an advance"
          size="md"
          error={failure}
          onClose={() => {
            setRecording(false);
            setFailure('');
          }}
        >
          <ModalBody title="Record an advance from a buyer">
            <AdvanceForm
              onClose={() => setRecording(false)}
              onFailure={setFailure}
              onRecorded={(a, slipWarning) => {
                setRecording(false);
                setFailure('');
                setDone(
                  `${formatPrice(a.amount, a.currency)} from ${a.buyer} is held for them. Apply it to a sale when it is priced.${
                    slipWarning
                      ? ` The slip was not attached (${slipWarning}); open it and attach it again.`
                      : ''
                  }`,
                );
                reload();
              }}
            />
          </ModalBody>
        </Modal>
      ) : null}

      {slips ? (
        <SlipsDialog
          ownerType="buyer_advance"
          ownerId={slips.id}
          title={`Advance from ${slips.buyer}`}
          canAttach={canRecord}
          onChanged={slipCounts.reload}
          onClose={() => setSlips(null)}
        />
      ) : null}

      {refunding ? (
        <Modal
          label="Give money back to a buyer"
          size="md"
          error={failure}
          onClose={() => {
            setRefunding(null);
            setFailure('');
          }}
        >
          <ModalBody title={`Give money back to ${refunding.buyer}`}>
            <RefundForm
              advance={refunding}
              money={money}
              onClose={() => setRefunding(null)}
              onFailure={setFailure}
              onRefunded={(amount) => {
                setRefunding(null);
                setFailure('');
                setDone(`${formatPrice(amount, currency)} was given back to the buyer.`);
                reload();
              }}
            />
          </ModalBody>
        </Modal>
      ) : null}

      <div className="mt-5 flex flex-col gap-5">
        <Card>
          <div className="flex flex-wrap items-end gap-4">
            <div>
              <p className="text-sm font-semibold text-muted">Held for buyers</p>
              <p className="text-2xl font-bold text-ink">
                {money(amountString(heldTotal(everything.value)))}
              </p>
              <p className="text-sm text-muted">
                What the cooperative owes them until it is applied to a sale or given back.
              </p>
            </div>
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Showing
              <select
                value={status}
                className={FILTER_CLASS}
                onChange={(e) => setStatus(e.target.value)}
              >
                <option value="">All advances</option>
                {ADVANCE_STATUSES.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
              Buyer
              <input
                type="search"
                value={search}
                autoComplete="off"
                placeholder="Part of the name"
                className={FILTER_CLASS}
                onChange={(e) => setSearch(e.target.value)}
              />
            </label>
          </div>
        </Card>

        {advances.error ? <Banner kind="danger">{errorMessage(advances.error)}</Banner> : null}
        {advances.isLoading ? (
          <Loading label="Loading advances…" />
        ) : advances.value.length === 0 ? (
          <Empty
            title="No advances"
            hint="Nothing matches. When a buyer pays before the coffee is priced, record it here or in the cash book."
          />
        ) : (
          <Card padded={false}>
            <Table caption="Advances from buyers">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Buyer
                  </th>
                  <th scope="col" className={TH}>
                    Received
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Paid
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Applied to sales
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Given back
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Held
                  </th>
                  <th scope="col" className={TH}>
                    Status
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {advances.value.map((a) => (
                  <Fragment key={a.id}>
                    <tr className={a.status === 'cancelled' ? 'text-muted' : ''}>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {a.buyer}
                        <span className="block font-mono text-xs font-normal text-muted">
                          {a.reference ?? '—'} · {labelFor(SALE_PAYMENT_METHODS, a.method)}
                        </span>
                      </th>
                      <td className={TD}>{new Date(a.received_at).toLocaleDateString()}</td>
                      <td className={`${TD} text-right`}>{money(a.amount)}</td>
                      <td className={`${TD} text-right`}>{money(a.applied)}</td>
                      <td className={`${TD} text-right`}>{money(a.refunded)}</td>
                      <td className={`${TD} text-right font-semibold text-ink`}>
                        {money(a.balance)}
                      </td>
                      <td className={TD}>
                        <Tag kind={tone(a.status)}>{labelFor(ADVANCE_STATUSES, a.status)}</Tag>
                        {a.void_reason ? (
                          <span className="block text-xs text-muted">{a.void_reason}</span>
                        ) : null}
                      </td>
                      <td className={`${TD} whitespace-nowrap`}>
                        <SlipButton
                          count={slipCounts.value[a.id] ?? 0}
                          canAttach={canRecord}
                          title={`the advance from ${a.buyer}`}
                          onPress={() => setSlips(a)}
                        />
                        <Button
                          variant="ghost"
                          onPress={() => setOpen(open === a.id ? null : a.id)}
                        >
                          {open === a.id ? 'Hide' : 'Details'}
                          <span className="sr-only"> of the advance from {a.buyer}</span>
                        </Button>
                        {canRecord && a.status === 'open' ? (
                          <Button
                            variant="ghost"
                            onPress={() => {
                              setFailure('');
                              setRefunding(a);
                            }}
                          >
                            Give back<span className="sr-only"> to {a.buyer}</span>
                          </Button>
                        ) : null}
                        {canRecord &&
                        a.status !== 'cancelled' &&
                        a.uses.length === 0 &&
                        a.refunds.length === 0 ? (
                          <Button variant="ghost" onPress={() => setCancelling(a.id)}>
                            Cancel<span className="sr-only"> the advance from {a.buyer}</span>
                          </Button>
                        ) : null}
                      </td>
                    </tr>
                    {open === a.id ? (
                      <tr>
                        <td colSpan={8} className={`${TD} bg-brand-soft/20`}>
                          {a.note ? <p className="mb-2 text-sm text-muted">{a.note}</p> : null}
                          {a.uses.length === 0 && a.refunds.length === 0 ? (
                            <p className="text-sm text-muted">
                              Nothing has been taken from this advance yet.
                            </p>
                          ) : (
                            <ul className="flex flex-col gap-1 text-sm">
                              {a.uses.map((u) => (
                                <li key={u.payment_id}>
                                  {money(u.amount)} applied to the sale to{' '}
                                  <span className="font-semibold">{u.buyer}</span> on{' '}
                                  {new Date(u.at).toLocaleDateString()}.
                                </li>
                              ))}
                              {a.refunds.map((r) => (
                                <li key={r.id}>
                                  {money(r.amount)} given back by{' '}
                                  {labelFor(SALE_PAYMENT_METHODS, r.method).toLowerCase()} on{' '}
                                  {new Date(r.refunded_at).toLocaleDateString()}: {r.reason}.
                                </li>
                              ))}
                            </ul>
                          )}
                        </td>
                      </tr>
                    ) : null}
                  </Fragment>
                ))}
              </tbody>
            </Table>
          </Card>
        )}

        {cancelling ? (
          <Confirm
            title="Cancel this advance?"
            detail="Only an advance nothing has been taken from can be cancelled. The books show the entry and its reversal; nothing is deleted."
            confirmLabel="Cancel advance"
            reasonLabel="Why was it recorded wrongly?"
            danger
            busy={busy}
            onConfirm={(reason) => cancel(cancelling, reason)}
            onCancel={() => setCancelling(null)}
          />
        ) : null}
      </div>
    </>
  );
}

/** Giving some or all of what is left of an advance back to the buyer. */
function RefundForm({
  advance,
  money,
  onClose,
  onRefunded,
  onFailure,
}: {
  advance: BuyerAdvance;
  money: (v: string) => string;
  onClose: () => void;
  onRefunded: (amount: string) => void;
  onFailure: (message: string) => void;
}) {
  const [refundId] = useState(() => crypto.randomUUID());
  const form = useForm({
    initial: {
      amount: editableAmount(advance.balance, advance.currency),
      method: 'bank_transfer',
      reference: '',
      reason: '',
    },
    rules: {
      amount: [
        required('How much is given back?'),
        pattern(AMOUNT_PATTERN, 'Use digits, e.g. 100000.'),
      ],
      method: [required('How is it paid back?')],
      reason: [required('Say why it is given back.')],
    },
    onSubmit: async (v) => {
      onFailure('');
      try {
        await api.post(`/buyer-advances/${advance.id}/refund`, {
          id: refundId,
          amount: v.amount.trim(),
          method: v.method,
          reason: v.reason.trim(),
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
        });
        onRefunded(v.amount.trim());
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });
  return (
    <form onSubmit={form.submit} className="flex max-w-xl flex-col gap-4" noValidate>
      <p className="text-sm text-muted">
        {money(advance.balance)} of this advance is still held for {advance.buyer}. The money leaves
        cash, bank or mobile money.
      </p>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          field={form.field('amount')}
          label={`Amount (${advance.currency})`}
          inputMode="decimal"
        />
        <SelectField
          field={form.field('method')}
          label="Paid back by"
          options={SALE_PAYMENT_METHODS}
        />
        <TextField
          field={form.field('reference')}
          label="Reference"
          hint="Transaction, cheque or slip number."
        />
        <TextField
          field={form.field('reason')}
          label="Why"
          hint="Kept with the entry in the books."
        />
      </div>
      <div className="flex gap-2">
        <Button type="submit" busy={form.submitting}>
          Give the money back
        </Button>
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
