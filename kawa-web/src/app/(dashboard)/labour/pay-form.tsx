'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Banner } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { METHOD_LABELS, formatMoney } from '@/lib/labour';
import type { LabourOwed, LabourPayment } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

const FIELD_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink';

/**
 * Paying a worker everything they are owed, and recording the cash or mobile money that went out.
 * The books are written by the API: Daily labour is debited and the cash or mobile money credited.
 */
export function PayForm({
  worker,
  onClose,
  onPaid,
}: {
  worker: LabourOwed;
  onClose: () => void;
  onPaid: (message: string) => void;
}) {
  // Made once, so a second press or a retry cannot pay the worker twice.
  const [id] = useState(() => crypto.randomUUID());
  const [method, setMethod] = useState<LabourPayment['method']>('cash');
  const [reference, setReference] = useState('');
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');

  async function pay() {
    setBusy(true);
    setFailure('');
    try {
      await api.post('/labour/payments', {
        id,
        worker_id: worker.worker_id,
        method,
        ...(reference.trim() ? { reference: reference.trim() } : {}),
      });
      onPaid(`${worker.full_name} paid ${formatMoney(worker.amount)}.`);
    } catch (e) {
      setFailure(errorMessage(e));
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted">
        {worker.days === 1 ? '1 day' : `${worker.days} days`} worked, since {worker.oldest_date}.
        Paying records <strong className="text-ink">{formatMoney(worker.amount)}</strong> going out
        of the cooperative&apos;s cash or mobile money.
      </p>
      <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
        Paid from
        <select
          value={method}
          onChange={(e) => setMethod(e.target.value as LabourPayment['method'])}
          className={FIELD_CLASS}
        >
          {Object.entries(METHOD_LABELS).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      </label>
      {method === 'mobile_money' ? (
        <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
          Transaction number (optional)
          <input
            value={reference}
            maxLength={60}
            onChange={(e) => setReference(e.target.value)}
            className={FIELD_CLASS}
          />
        </label>
      ) : null}
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      <div className="flex gap-2">
        <Button busy={busy} onPress={() => void pay()}>
          Record payment
        </Button>
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
