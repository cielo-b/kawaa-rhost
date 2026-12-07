'use client';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { LOT_STATUS } from '@/lib/milling';
import type { MillingLot } from '@/lib/models';
import { kilos, money } from '@/lib/oversight';

/** Everything about one lot that the table has no room for, including its payments. */
export function LotDetails({
  lot,
  onClose,
  onCancelPayment,
}: {
  lot: MillingLot;
  onClose: () => void;
  /** Left out for someone who may not cancel payments. */
  onCancelPayment?: (paymentId: string) => void;
}) {
  const m = (v: string) => money(v, lot.currency);
  const title = `${lot.number} · ${lot.client_name}`;
  return (
    <Modal label={title} onClose={onClose}>
      <ModalBody title={title}>
        <div className="flex flex-col gap-3 text-sm">
          <p className="text-muted">
            {[LOT_STATUS[lot.status] ?? lot.status, lot.client_contact, lot.client_work_address]
              .filter(Boolean)
              .join(' · ')}
          </p>
          <p>
            Received {new Date(lot.received_at).toLocaleDateString()}, {lot.received_sacks} sacks:{' '}
            {lot.lines.map((l) => `${l.grade_name ?? 'Parchment'} ${kilos(l.kg)}`).join(' · ')}
          </p>
          <p>
            Fee {m(lot.amount)} · paid {m(lot.paid)} · owed {m(lot.balance)}
          </p>
          {lot.outputs.length > 0 ? (
            <ul className="divide-y divide-line rounded-field border border-line">
              {lot.outputs.map((o) => (
                <li key={o.screen_id} className="flex justify-between gap-3 px-3 py-1.5">
                  <span>{o.screen_name}</span>
                  <span className="font-medium text-ink">
                    {kilos(o.kg)} · {o.sacks} sacks
                  </span>
                </li>
              ))}
            </ul>
          ) : null}
          {lot.released_at ? (
            <p className="text-muted">
              Collected by {lot.collected_by} on {new Date(lot.released_at).toLocaleDateString()}
              {lot.on_credit ? ', on credit' : ''}
            </p>
          ) : null}
          {lot.note ? <p className="text-muted">Note: {lot.note}</p> : null}
          {lot.cancel_reason ? <p className="text-muted">Cancelled: {lot.cancel_reason}</p> : null}
          {lot.payments.length > 0 ? (
            <ul>
              {lot.payments.map((p) => (
                <li key={p.id} className="flex flex-wrap items-center justify-between gap-2 py-1">
                  <span className={p.voided_at ? 'text-muted line-through' : ''}>
                    Paid {m(p.amount)} · {p.method.replace('_', ' ')} ·{' '}
                    {new Date(p.received_at).toLocaleDateString()}
                  </span>
                  {!p.voided_at && onCancelPayment ? (
                    <Button size="sm" variant="ghost" onPress={() => onCancelPayment(p.id)}>
                      Cancel<span className="sr-only"> payment of {m(p.amount)}</span>
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : null}
          <div>
            <Button variant="ghost" onPress={onClose}>
              Close
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}
