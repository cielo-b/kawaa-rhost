'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SlipPicker } from '@/components/ui/slip-picker';
import { SelectField, TextField } from '@/components/ui/fields';
import { api } from '@/lib/api';
import { pattern, required, useForm } from '@/lib/form';
import { SALE_PAYMENT_METHODS, type BuyerAdvance } from '@/lib/models';
import { AMOUNT_PATTERN } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { sendSlip } from '@/lib/slip-upload';

const today = () => new Date().toISOString().slice(0, 10);

/**
 * Money a buyer paid before there is a priced sale to put it against.
 *
 * It is held for the buyer, as a debt of the cooperative, until it is applied to a sale when that is
 * priced or given back. Used by the Buyer advances page and by the cash book. It holds a client id for as
 * long as the form is open, so pressing the button twice records one advance and not two.
 */
export function AdvanceForm({
  onClose,
  onRecorded,
  onFailure,
}: {
  onClose: () => void;
  onRecorded: (advance: BuyerAdvance, slipWarning?: string) => void;
  onFailure: (message: string) => void;
}) {
  const [advanceId] = useState(() => crypto.randomUUID());
  const [slip, setSlip] = useState<File | null>(null);
  const form = useForm({
    initial: {
      buyer: '',
      amount: '',
      method: 'bank_transfer',
      received_on: today(),
      reference: '',
      note: '',
    },
    rules: {
      buyer: [required('Say who paid.')],
      amount: [required('How much was paid?'), pattern(AMOUNT_PATTERN, 'Use digits, e.g. 300000.')],
      method: [required('How was it paid?')],
      received_on: [required('When did it arrive?')],
    },
    onSubmit: async (v) => {
      onFailure('');
      try {
        const advance = await api.post<BuyerAdvance>('/buyer-advances', {
          id: advanceId,
          buyer: v.buyer.trim(),
          amount: v.amount.trim(),
          method: v.method,
          // Today is left to the server; an earlier day goes as midday, which is never in the future.
          ...(v.received_on < today() ? { received_at: `${v.received_on}T12:00:00Z` } : {}),
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
          ...(v.note.trim() ? { note: v.note.trim() } : {}),
        });
        const why = await sendSlip('buyer_advance', advanceId, slip);
        onRecorded(advance, why ?? undefined);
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
        Money a buyer paid before the coffee is sold or priced. It is held for them, and applied to
        a sale when there is one, or given back.
      </p>
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          field={form.field('buyer')}
          label="Buyer"
          hint="Write the name as it will be on the sale."
        />
        <TextField field={form.field('amount')} label="Amount" inputMode="decimal" />
        <SelectField field={form.field('method')} label="Paid by" options={SALE_PAYMENT_METHODS} />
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
        <TextField
          field={form.field('note')}
          label="Note"
          hint="For example the contract or order."
        />
      </div>
      <SlipPicker
        file={slip}
        onChange={setSlip}
        label="Bank slip or mobile money message"
        hint="A photo or a PDF, up to 5 MB. Optional."
      />
      <div className="flex gap-2">
        <Button type="submit" busy={form.submitting}>
          Record advance
        </Button>
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
