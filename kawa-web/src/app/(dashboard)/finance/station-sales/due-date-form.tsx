'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { api } from '@/lib/api';
import type { StockReceivable } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

/**
 * The date a buyer is to have paid a sale by. It is agreed with the buyer, usually when the sale is
 * priced, and may be changed when something is arranged afterwards; each change is kept with the date it
 * replaced. Cleared, the sale is owed with no date agreed, which is never reported as late.
 */
export function DueDateForm({
  sale,
  onClose,
  onSaved,
  onFailure,
}: {
  sale: StockReceivable;
  onClose: () => void;
  onSaved: (message: string) => void;
  onFailure: (message: string) => void;
}) {
  const [due, setDue] = useState(sale.due_on ?? '');
  const [busy, setBusy] = useState(false);
  // It cannot fall due before the sale was made.
  const made = sale.at.slice(0, 10);

  /** Which button is working, so only that one spins. */
  const [saving, setSaving] = useState<'save' | 'remove' | null>(null);
  const save = async (value: string | null) => {
    setSaving(value === null ? 'remove' : 'save');
    setBusy(true);
    onFailure('');
    try {
      await api.put(`/stock/out-requests/${sale.id}/payment-terms`, { due_on: value });
      onSaved(
        value
          ? `The rest is due by ${value}.`
          : 'No date is agreed now: the sale is owed but will not be reported as late.',
      );
    } catch (e) {
      onFailure(errorMessage(e));
    } finally {
      setBusy(false);
      setSaving(null);
    }
  };

  return (
    <form
      className="flex max-w-xl flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void save(due === '' ? null : due);
      }}
    >
      <p className="text-sm text-muted">
        When the buyer is to have paid the {sale.buyer} sale by. After this date, what is still owed
        is reported as late.
      </p>
      <label className="flex max-w-xs flex-col gap-1.5 text-sm font-semibold text-ink">
        Payment due
        <input
          type="date"
          value={due}
          min={made}
          className="rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink"
          onChange={(e) => setDue(e.target.value)}
        />
      </label>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" busy={saving === 'save'} disabled={busy}>
          Save the date
        </Button>
        {sale.due_on ? (
          <Button
            variant="ghost"
            busy={saving === 'remove'}
            disabled={busy}
            onPress={() => void save(null)}
          >
            Remove the date
          </Button>
        ) : null}
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
