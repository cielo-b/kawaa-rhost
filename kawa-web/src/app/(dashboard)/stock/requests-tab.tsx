'use client';

import { useState } from 'react';

import { CallApprovers } from '@/components/call-approvers';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Modal } from '@/components/ui/modal';
import { Banner, Card } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { AMOUNT_PATTERN, formatPrice } from '@/lib/money';
import type { StockOutRequest } from '@/lib/models';
import { REQUEST_STATUS_LABELS, carrierText, kgText } from '@/lib/stock';

const when = (iso: string) => new Date(iso).toLocaleString();
const TAGS = {
  pending: 'bg-amber-100 text-amber-900',
  approved: 'bg-green-100 text-green-900',
  rejected: 'bg-red-100 text-red-900',
} as const;

/**
 * The send-outs and sales the storekeeper asked for. Somebody who holds the stock approver role
 * approves or rejects each; until then its kilos are reserved. Presentational: the page decides.
 */
export function RequestsTab({
  requests,
  stationNames,
  canApprove,
  canSetPrice,
  userId = null,
  busy,
  onDecide,
  onSetPrices,
}: {
  requests: StockOutRequest[];
  /** Station names by id; given when several stations are listed together, to show a column. */
  stationNames?: Record<string, string> | undefined;
  canApprove: boolean;
  /** The sales manager: sets the price of a sale once it has gone out. */
  canSetPrice: boolean;
  /** The signed-in person, left out of who to call: they cannot approve their own. */
  userId?: string | null;
  busy: boolean;
  onDecide: (request: StockOutRequest, decision: 'approve' | 'reject', reason?: string) => void;
  onSetPrices: (
    request: StockOutRequest,
    prices: { line_no: number; price_per_kg: string }[],
    dueOn?: string,
  ) => Promise<string | null>;
}) {
  const [rejecting, setRejecting] = useState<string | null>(null);
  const [pricing, setPricing] = useState<StockOutRequest | null>(null);
  const showActions = canApprove || canSetPrice;
  return (
    <Card padded={false}>
      <Table caption="Send-outs and sales waiting for approval, and those decided">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              Asked
            </th>
            {stationNames ? (
              <th scope="col" className={TH}>
                Station
              </th>
            ) : null}
            <th scope="col" className={TH}>
              What
            </th>
            <th scope="col" className={TH}>
              To
            </th>
            <th scope="col" className={TH}>
              Carrier
            </th>
            <th scope="col" className={TH}>
              Status
            </th>
            {showActions ? (
              <th scope="col" className={TH}>
                <span className="sr-only">Actions</span>
              </th>
            ) : null}
          </tr>
        </thead>
        <tbody>
          {requests.length === 0 ? (
            <tr>
              <td
                colSpan={(showActions ? 6 : 5) + (stationNames ? 1 : 0)}
                className={`${TD} text-muted`}
              >
                Nothing has been asked to go out yet.
              </td>
            </tr>
          ) : (
            requests.map((r) => (
              <tr key={r.id}>
                <td className={TD}>
                  {when(r.requested_at)}
                  <span className="block text-xs text-muted">by {r.requested_by ?? '—'}</span>
                </td>
                {stationNames ? <td className={TD}>{stationNames[r.facility_id] ?? '—'}</td> : null}
                <td className={TD}>
                  {r.lines.map((l) => (
                    <span key={`${l.grade_id ?? 'none'}|${l.coffee_form}`} className="block">
                      <span className="font-semibold text-ink">{l.grade_name ?? 'No grade'}</span>{' '}
                      {kgText(l.kg)}
                      <span className="text-xs text-muted">
                        {' '}
                        · {l.sacks} sacks
                        {l.price_per_kg
                          ? ` · ${formatPrice(l.price_per_kg, r.currency ?? 'RWF')} a kg`
                          : ''}
                      </span>
                    </span>
                  ))}
                  <span className="block text-xs text-muted">
                    Total {kgText(r.total_kg)}
                    {r.amount ? ` · ${formatPrice(r.amount, r.currency ?? 'RWF')}` : ''}
                  </span>
                </td>
                <td className={TD}>
                  {r.counterparty ?? '—'}
                  <span className="block text-xs text-muted">
                    {r.purpose === 'sale' ? 'Sale' : 'Transfer'}
                  </span>
                </td>
                <td className={TD}>{carrierText(r)}</td>
                <td className={TD}>
                  <span
                    className={`inline-block rounded-full px-2.5 py-0.5 text-xs font-bold ${TAGS[r.status]}`}
                  >
                    {REQUEST_STATUS_LABELS[r.status]}
                  </span>
                  {r.purpose === 'sale' && r.status === 'approved' && (canSetPrice || r.priced) ? (
                    <span className="block text-xs text-muted">
                      {r.priced ? 'Priced' : 'Waiting for a price'}
                    </span>
                  ) : null}
                  {r.decision_reason ? (
                    <span className="block text-xs text-muted">{r.decision_reason}</span>
                  ) : null}
                  {r.decided_by ? (
                    <span className="block text-xs text-muted">by {r.decided_by}</span>
                  ) : null}
                  {r.status === 'pending' ? (
                    <CallApprovers people={r.approvers} userId={userId} />
                  ) : null}
                </td>
                {showActions ? (
                  <td className={TD}>
                    {canSetPrice && r.purpose === 'sale' && r.status === 'approved' ? (
                      <Button
                        size="sm"
                        variant={r.priced ? 'ghost' : 'primary'}
                        onPress={() => setPricing(r)}
                      >
                        {r.priced ? 'Change prices' : 'Set prices'}
                        <span className="sr-only">
                          {' '}
                          of the sale to {r.counterparty ?? 'the buyer'}
                        </span>
                      </Button>
                    ) : null}
                    {canApprove && r.status === 'pending' ? (
                      rejecting === r.id ? (
                        <Confirm
                          title="Reject this send-out?"
                          detail="The coffee stays in stock. The reason is kept and the storekeeper sees it."
                          confirmLabel="Reject"
                          reasonLabel="Why is it rejected?"
                          danger
                          busy={busy}
                          onConfirm={(reason) => {
                            setRejecting(null);
                            onDecide(r, 'reject', reason);
                          }}
                          onCancel={() => setRejecting(null)}
                        />
                      ) : (
                        <div className="flex gap-2">
                          <Button size="sm" busy={busy} onPress={() => onDecide(r, 'approve')}>
                            Approve
                            <span className="sr-only">
                              {' '}
                              {kgText(r.total_kg)} to {r.counterparty ?? 'nobody'}
                            </span>
                          </Button>
                          <Button size="sm" variant="ghost" onPress={() => setRejecting(r.id)}>
                            Reject
                            <span className="sr-only">
                              {' '}
                              {kgText(r.total_kg)} to {r.counterparty ?? 'nobody'}
                            </span>
                          </Button>
                        </div>
                      )
                    ) : null}
                  </td>
                ) : null}
              </tr>
            ))
          )}
        </tbody>
      </Table>
      {pricing ? (
        <PriceDialog request={pricing} onClose={() => setPricing(null)} onSave={onSetPrices} />
      ) : null}
    </Card>
  );
}

/** Setting the price per kg of each line of a sale, in a dialog. */
function PriceDialog({
  request,
  onClose,
  onSave,
}: {
  request: StockOutRequest;
  onClose: () => void;
  onSave: (
    request: StockOutRequest,
    prices: { line_no: number; price_per_kg: string }[],
    dueOn?: string,
  ) => Promise<string | null>;
}) {
  const [typed, setTyped] = useState<Record<number, string>>(() =>
    Object.fromEntries(
      request.lines.map((l) => [l.line_no, l.price_per_kg ? String(Number(l.price_per_kg)) : '']),
    ),
  );
  const [failure, setFailure] = useState('');
  const [saving, setSaving] = useState(false);
  // When the buyer is to have paid by, if it was agreed. Left empty it is not touched.
  const [dueOn, setDueOn] = useState('');

  async function save() {
    const bad = request.lines.find(
      (l) => !AMOUNT_PATTERN.test((typed[l.line_no] ?? '').trim()) || Number(typed[l.line_no]) <= 0,
    );
    if (bad) {
      setFailure(`${bad.grade_name ?? 'No grade'}: give the price per kg, like 3500.`);
      return;
    }
    setSaving(true);
    setFailure('');
    const error = await onSave(
      request,
      request.lines.map((l) => ({
        line_no: l.line_no,
        price_per_kg: (typed[l.line_no] ?? '').trim(),
      })),
      dueOn,
    );
    setSaving(false);
    if (error) setFailure(error);
    else onClose();
  }

  return (
    <Modal
      label={`Set the prices of the sale to ${request.counterparty ?? 'the buyer'}`}
      onClose={onClose}
    >
      <Card heading={`Prices: sale to ${request.counterparty ?? 'the buyer'}`}>
        <div className="flex max-w-xl flex-col gap-4">
          <p className="text-sm text-muted">
            The price per kg {request.currency ?? ''} of each line that went out. The storekeeper
            never sees these.
          </p>
          {request.lines.map((l) => (
            <div key={l.line_no} className="grid grid-cols-[1fr_1fr] items-end gap-3">
              <p className="pb-2 text-base font-bold text-ink">
                {l.grade_name ?? 'No grade'}{' '}
                <span className="text-sm font-normal text-muted">{kgText(l.kg)}</span>
              </p>
              <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                Price per kg
                <input
                  value={typed[l.line_no] ?? ''}
                  inputMode="decimal"
                  className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
                  aria-label={`Price per kg of ${l.grade_name ?? 'no grade'}`}
                  placeholder="3500"
                  onChange={(e) => setTyped((t) => ({ ...t, [l.line_no]: e.target.value }))}
                />
              </label>
            </div>
          ))}
          <label className="flex max-w-xs flex-col gap-1 text-xs font-semibold text-muted">
            Payment due (optional)
            <input
              type="date"
              value={dueOn}
              min={new Date().toISOString().slice(0, 10)}
              className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
              onChange={(e) => setDueOn(e.target.value)}
            />
            <span className="font-normal">
              If the buyer is to pay later or in parts, the date the rest is due by. Without one,
              the sale is owed but never reported as late.
            </span>
          </label>
          {failure ? <Banner kind="danger">{failure}</Banner> : null}
          <div className="flex gap-2">
            <Button busy={saving} onPress={() => void save()}>
              Save prices
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </div>
      </Card>
    </Modal>
  );
}
