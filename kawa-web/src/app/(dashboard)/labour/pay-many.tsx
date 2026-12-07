'use client';

import { useEffect, useRef, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { METHOD_LABELS, formatMoney, owedTotal } from '@/lib/labour';
import type { LabourOwed, LabourPayment } from '@/lib/models';
import { payEach, type PayOutcome } from '@/lib/pay-workers';
import { errorMessage } from '@/lib/problem';

const FIELD_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink';

const count = (n: number) => (n === 1 ? '1 worker' : `${n} workers`);

/**
 * Ticking who to pay, all at once or one by one, and paying each everything they are owed. A payment
 * is never removed, so the total is confirmed before any money is recorded.
 */
export function PayMany({
  workers,
  placeOf,
  onClose,
  onDone,
}: {
  workers: LabourOwed[];
  /** Where each works, said beside their name when the list spans several stations. */
  placeOf?: (workerId: string) => string | undefined;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [search, setSearch] = useState('');
  const [method, setMethod] = useState<LabourPayment['method']>('cash');
  const [reference, setReference] = useState('');
  const [asking, setAsking] = useState(false);
  const [progress, setProgress] = useState<number | null>(null);
  const [outcome, setOutcome] = useState<PayOutcome | null>(null);
  /** Workers paid since this list was read. */
  const [paid, setPaid] = useState<ReadonlySet<string>>(new Set());
  // One id for each worker, kept, so that trying again cannot pay anybody twice.
  const [ids] = useState(() => new Map<string, string>());
  const closed = useRef(false);
  useEffect(() => {
    closed.current = false;
    return () => {
      closed.current = true;
    };
  }, []);

  const unpaid = workers.filter((w) => !paid.has(w.worker_id));
  const term = search.trim().toLowerCase();
  const shown = unpaid.filter((w) => w.full_name.toLowerCase().includes(term));
  const chosen = unpaid.filter((w) => picked.has(w.worker_id));
  const total = formatMoney(owedTotal(chosen));
  const ticked = shown.filter((w) => picked.has(w.worker_id)).length;
  const all = shown.length > 0 && ticked === shown.length;
  const busy = progress !== null;

  const tick = (list: LabourOwed[], on: boolean) => {
    const next = new Set(picked);
    for (const w of list) {
      if (on) next.add(w.worker_id);
      else next.delete(w.worker_id);
    }
    setPicked(next);
    setAsking(false);
  };

  const pay = async () => {
    setOutcome(null);
    setProgress(0);
    const result = await payEach(
      chosen,
      (w) => {
        const id = ids.get(w.worker_id) ?? crypto.randomUUID();
        ids.set(w.worker_id, id);
        return api.post('/labour/payments', {
          id,
          worker_id: w.worker_id,
          method,
          ...(method === 'mobile_money' && reference.trim() ? { reference: reference.trim() } : {}),
        });
      },
      { reason: errorMessage, stop: () => closed.current, progress: setProgress },
    );
    if (closed.current) return;
    if (result.failed.length === 0) {
      const who = result.paid.length === 1 ? result.paid[0]!.full_name : count(result.paid.length);
      onDone(`${who} paid ${formatMoney(owedTotal(result.paid))}.`);
      return;
    }
    setPaid(new Set([...paid, ...result.paid.map((w) => w.worker_id)]));
    setOutcome(result);
    setProgress(null);
    setAsking(false);
  };

  return (
    <div className="flex flex-col gap-4">
      <label className="text-sm text-ink">
        <span className="sr-only">Search workers</span>
        <input
          type="search"
          value={search}
          disabled={busy}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Search workers…"
          className={FIELD_CLASS}
        />
      </label>

      <div className="rounded-field border border-line">
        <label className="flex items-center gap-3 border-b border-line px-3 py-2 text-sm font-semibold text-ink">
          <input
            type="checkbox"
            checked={all}
            disabled={busy || shown.length === 0}
            ref={(el) => {
              if (el) el.indeterminate = ticked > 0 && !all;
            }}
            onChange={() => tick(shown, !all)}
          />
          {term ? `Select all ${shown.length} found` : `Select all ${shown.length}`}
        </label>
        {shown.length === 0 ? (
          <p className="px-3 py-3 text-sm text-muted">No worker matches.</p>
        ) : (
          <ul className="max-h-64 divide-y divide-line/60 overflow-y-auto">
            {shown.map((w) => (
              <li key={w.worker_id}>
                <label className="flex items-center gap-3 px-3 py-2 text-sm text-ink hover:bg-brand-soft">
                  <input
                    type="checkbox"
                    checked={picked.has(w.worker_id)}
                    disabled={busy}
                    onChange={(e) => tick([w], e.target.checked)}
                  />
                  <span className="flex-1">
                    {w.full_name}
                    <span className="block text-xs text-muted">
                      {w.days === 1 ? '1 day' : `${w.days} days`} since {w.oldest_date}
                      {placeOf?.(w.worker_id) ? ` · ${placeOf(w.worker_id)}` : ''}
                    </span>
                  </span>
                  <span className="font-semibold whitespace-nowrap">{formatMoney(w.amount)}</span>
                </label>
              </li>
            ))}
          </ul>
        )}
      </div>

      <p className="text-sm font-semibold text-ink" role="status">
        {progress !== null
          ? `Paying… ${progress} of ${chosen.length}`
          : `${count(chosen.length)} selected · ${total}`}
      </p>

      <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
        Paid from
        <select
          value={method}
          disabled={busy}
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
          Transaction number (optional, saved on each payment)
          <input
            value={reference}
            maxLength={60}
            disabled={busy}
            onChange={(e) => setReference(e.target.value)}
            className={FIELD_CLASS}
          />
        </label>
      ) : null}

      {outcome ? (
        <Banner kind="danger">
          {count(outcome.paid.length)} paid. {outcome.failed.length} not paid:{' '}
          {outcome.failed
            .slice(0, 5)
            .map((f) => `${f.worker.full_name} (${f.reason})`)
            .join('; ')}
          {outcome.failed.length > 5 ? `; and ${outcome.failed.length - 5} more` : ''}
        </Banner>
      ) : null}

      {asking ? (
        <Confirm
          title={`Pay ${count(chosen.length)} ${total}?`}
          detail="A payment cannot be changed or removed. Keep this open until it finishes."
          confirmLabel="Record payments"
          busy={busy}
          onConfirm={() => void pay()}
          onCancel={() => setAsking(false)}
        />
      ) : (
        <div className="flex gap-2">
          <Button disabled={chosen.length === 0} onPress={() => setAsking(true)}>
            Pay selected
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Close
          </Button>
        </div>
      )}
    </div>
  );
}
