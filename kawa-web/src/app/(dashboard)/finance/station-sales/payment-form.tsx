'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SlipPicker } from '@/components/ui/slip-picker';
import { SelectField, TextField } from '@/components/ui/fields';
import { api } from '@/lib/api';
import { pattern, required, useForm } from '@/lib/form';
import { advanceLabel, choicesFor } from '@/lib/advances';
import { SALE_PAYMENT_METHODS, type BuyerAdvance, type StockReceivable } from '@/lib/models';
import { AMOUNT_PATTERN, editableAmount, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { sendSlip } from '@/lib/slip-upload';

/** Today as a date, in the form the API and the date picker use. */
const today = () => new Date().toISOString().slice(0, 10);

/**
 * When the money arrived, as the API takes it. Today is left to the server (it is already "now");
 * an earlier day is sent as midday, which is never in the future and falls on the right date in the books.
 */
export function receivedAt(day: string): string | undefined {
  return day === '' || day >= today() ? undefined : `${day}T12:00:00Z`;
}

/**
 * Money received against one sale. It holds a client id for the whole time the form is open, so pressing
 * the button twice, or again after a dropped connection, records one payment and not two.
 *
 * Used by the Sales page and by the cash book, so a buyer's payment is recorded the same way, against
 * the sale it settles, from either. The amount starts as what is still owed, since most buyers pay in
 * full; the API refuses more than that.
 *
 * When the buyer has paid in advance, "Use an advance from the buyer" settles the sale out of that money
 * instead of recording money coming in. This buyer's advances are listed first; another buyer's are
 * there too, under their own heading, in case the name was written differently.
 */
export function PaymentForm({
  sale,
  money,
  onClose,
  onRecorded,
  onFailure,
  advances = [],
}: {
  sale: StockReceivable;
  money: (v: string) => string;
  onClose: () => void;
  /** Called with the amount that was recorded, and why the slip was not attached if it was not. */
  onRecorded: (amount: string, slipWarning?: string) => void;
  onFailure: (message: string) => void;
  /** Advances from buyers that still hold money. Left out when there are none or they cannot be seen. */
  advances?: BuyerAdvance[];
}) {
  const [paymentId] = useState(() => crypto.randomUUID());
  const [slip, setSlip] = useState<File | null>(null);
  const choices = choicesFor(advances, sale.buyer);
  const methods = [
    ...SALE_PAYMENT_METHODS,
    ...(choices.theirs.length + choices.others.length > 0
      ? [{ value: 'advance' as const, label: 'Use an advance from the buyer' }]
      : []),
  ];
  const form = useForm({
    initial: {
      amount: editableAmount(sale.outstanding, sale.currency),
      method: 'cash',
      advance: '',
      received_on: today(),
      reference: '',
      note: '',
    },
    rules: {
      amount: [required('How much was paid?'), pattern(AMOUNT_PATTERN, 'Use digits, e.g. 100000.')],
      method: [required('How was it paid?')],
      received_on: [required('When did it arrive?')],
    },
    onSubmit: async (v) => {
      onFailure('');
      if (v.method === 'advance' && v.advance === '') {
        return { field: 'advance', kind: 'required', message: 'Choose which advance to use.' };
      }
      try {
        const at = receivedAt(v.received_on);
        await api.post(`/stock/out-requests/${sale.id}/payments`, {
          id: paymentId,
          amount: v.amount.trim(),
          method: v.method,
          ...(v.method === 'advance' ? { advance_id: v.advance } : {}),
          ...(at ? { received_at: at } : {}),
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
          ...(v.note.trim() ? { note: v.note.trim() } : {}),
        });
        // Money applied from an advance is not a payment received, so there is no slip for it.
        const why = v.method === 'advance' ? null : await sendSlip('sale_payment', paymentId, slip);
        onRecorded(v.amount.trim(), why ?? undefined);
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  const applying = form.values.method === 'advance';
  const chosen = advances.find((a) => a.id === form.values.advance);

  return (
    <form onSubmit={form.submit} className="flex max-w-xl flex-col gap-4" noValidate>
      <p className="text-sm text-muted">Still owed on this sale: {money(sale.outstanding)}.</p>
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField field={form.field('method')} label="Paid by" options={methods} />
        {applying ? (
          <SelectField
            field={form.field('advance')}
            label="Which advance"
            placeholder="Choose an advance"
            groups={[
              ...(choices.theirs.length
                ? [
                    {
                      label: `From ${sale.buyer}`,
                      options: choices.theirs.map((a) => ({ value: a.id, label: advanceLabel(a) })),
                    },
                  ]
                : []),
              ...(choices.others.length
                ? [
                    {
                      label: "Another buyer's advance",
                      options: choices.others.map((a) => ({ value: a.id, label: advanceLabel(a) })),
                    },
                  ]
                : []),
            ]}
          />
        ) : null}
        <TextField
          field={form.field('amount')}
          label={`Amount (${sale.currency})`}
          inputMode="decimal"
          hint={
            chosen
              ? `This advance holds ${formatPrice(chosen.balance, chosen.currency)}.`
              : undefined
          }
        />
        {applying ? null : (
          <>
            <TextField
              field={form.field('received_on')}
              label="Date received"
              type="date"
              max={today()}
            />
            <TextField
              field={form.field('reference')}
              label="Reference"
              hint="Transaction, cheque or slip number."
            />
          </>
        )}
        <TextField field={form.field('note')} label="Note" />
      </div>
      {applying ? null : (
        <SlipPicker
          file={slip}
          onChange={setSlip}
          label="Bank slip or mobile money message"
          hint="A photo or a PDF, up to 5 MB. Optional."
        />
      )}
      {applying ? (
        <p className="text-sm text-muted">
          No money comes in. The sale is settled out of money the buyer already paid, which the
          cooperative was holding for them.
        </p>
      ) : null}
      <div className="flex gap-2">
        <Button type="submit" busy={form.submitting}>
          {applying ? 'Apply the advance' : 'Record payment'}
        </Button>
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
