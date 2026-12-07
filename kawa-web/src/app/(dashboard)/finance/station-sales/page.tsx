'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { SlipButton } from '@/components/slip-button';
import { SlipsDialog } from '@/components/slips-dialog';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import {
  SALE_PAYMENT_SHOWN,
  SALE_STATUSES,
  labelFor,
  type BuyerAdvance,
  type Facility,
  type StockReceivable,
  type StockReceivables,
} from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import {
  SALE_SHOW_OPTIONS,
  canTakePayment,
  dueText,
  mergeReceivables,
  saleTone,
  type SaleShow,
} from '@/lib/receivables';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSlipCounts } from '@/lib/use-slip-counts';
import { kgText } from '@/lib/stock';
import { DueDateForm } from './due-date-form';
import { PaymentForm } from './payment-form';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

export default function StationSalesPage() {
  return (
    <Guard permissions={['stock.price.view', 'stock.price.set', 'stock.payment.record']}>
      <StationSales />
    </Guard>
  );
}

/**
 * What each washing station's buyers owe: every priced sale with what it came
 * to, what has been paid and what is still owed. The dates choose which sales
 * are shown and added up as sold and paid; a sale still owed on is always shown.
 *
 * The accountant records each payment against the sale it settles. A sale can be
 * paid in parts; a payment made by mistake is cancelled with a reason and stays
 * listed, so the record of what happened is never lost. The API refuses a
 * payment larger than what is still owed.
 */
function StationSales() {
  const user = useSession();
  const [stationId, setStationId] = useState('');
  const [range, setRange] = useState(() => lastDays(90));
  const [show, setShow] = useState<SaleShow>('all');
  const [open, setOpen] = useState<string | null>(null);
  const [failure, setFailure] = useState('');

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const seesSales = (f: Facility) =>
    user.can('stock.price.view', f.id) ||
    user.can('stock.price.set', f.id) ||
    user.can('stock.payment.record', f.id);
  const stations = facilities.value.filter(
    (f) =>
      (f.type === 'washing_station' || (user.hasDryMill && f.type === 'dry_mill')) && seesSales(f),
  );
  // '' means every station, combined.
  const station = stations.find((s) => s.id === stationId) ?? null;
  const scope = station ? [station.id] : stations.map((s) => s.id);
  const scopeKey = scope.join(',');
  const stationName = Object.fromEntries(stations.map((s) => [s.id, s.name]));
  const showStation = !station && stations.length > 1;

  // Advances the buyers paid before there was a sale. Whoever may not see them simply gets none, and the
  // payment form then offers only the ways money arrives.
  const advances = useResource<BuyerAdvance[]>(
    () => api.items<BuyerAdvance>('/buyer-advances', { status: 'open' }),
    [],
    [],
  );
  const sales = useResource<StockReceivables | null>(
    () =>
      scope.length === 0
        ? Promise.resolve(null)
        : Promise.all(
            scope.map((id) =>
              api.get<StockReceivables>('/stock/receivables', {
                facility_id: id,
                from: range.from,
                to: range.to,
                ...(show === 'all' ? {} : { status: show }),
              }),
            ),
          ).then((all) => (all.length === 1 ? (all[0] ?? null) : mergeReceivables(all))),
    null,
    [scopeKey, range.from, range.to, show],
  );
  const data = sales.value;
  const money = (v: string) =>
    `${formatPrice(v, data?.currency ?? 'RWF')} ${data?.currency ?? ''}`.trim();
  // What may be done to a sale depends on the station that made it.
  const canRecordAt = (id: string) => user.can('stock.payment.record', id);
  // The sales manager agrees the date when pricing, and the accountant who collects may change it.
  const canAgreeDateAt = (id: string) => user.can('stock.price.set', id) || canRecordAt(id);
  const opened = data?.items.find((s) => s.id === open) ?? null;

  return (
    <>
      <PageHeader
        title="Station sales"
        subtitle="Coffee sold from each washing station's stock: what each sale came to, what the buyer has paid, and what is still owed."
      />

      {facilities.isLoading ? (
        <Loading label="Loading stations…" />
      ) : facilities.error ? (
        <Banner kind="danger">{errorMessage(facilities.error)}</Banner>
      ) : stations.length === 0 ? (
        <Empty title="No washing station" hint="You may not see selling prices at any station." />
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <div className="flex flex-wrap items-end gap-3">
              {stations.length > 1 ? (
                <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                  Station
                  <select
                    value={station?.id ?? ''}
                    className={FILTER_CLASS}
                    onChange={(e) => {
                      setStationId(e.target.value);
                      setOpen(null);
                    }}
                  >
                    <option value="">All stations</option>
                    {stations.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.name}
                      </option>
                    ))}
                  </select>
                </label>
              ) : (
                <span className="text-lg font-bold text-ink">{stations[0]?.name}</span>
              )}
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
                  value={show}
                  className={FILTER_CLASS}
                  onChange={(e) => setShow(e.target.value as SaleShow)}
                >
                  {SALE_SHOW_OPTIONS.map((o) => (
                    <option key={o.value} value={o.value}>
                      {o.label}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          </Card>

          {failure ? <Banner kind="danger">{failure}</Banner> : null}
          {sales.error ? <Banner kind="danger">{errorMessage(sales.error)}</Banner> : null}

          {!data ? (
            <Loading label="Loading the sales…" />
          ) : (
            <>
              {data.unpriced_sales > 0 ? (
                <Banner kind="warn">
                  {data.unpriced_sales === 1
                    ? 'One sale has gone out but has no price yet, so there is nothing to collect on it.'
                    : `${data.unpriced_sales} sales have gone out but have no price yet, so there is nothing to collect on them.`}{' '}
                  A sales manager sets the price on the Stock page.
                </Banner>
              ) : null}

              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <Card>
                  <p className="text-sm font-semibold text-muted">Sold</p>
                  <p className="mt-1 text-2xl font-bold text-ink">{money(data.total_amount)}</p>
                  <p className="mt-1 text-xs text-muted">In these dates.</p>
                </Card>
                <Card>
                  <p className="text-sm font-semibold text-muted">Paid</p>
                  <p className="mt-1 text-2xl font-bold text-ink">{money(data.total_paid)}</p>
                  <p className="mt-1 text-xs text-muted">On the sales in these dates.</p>
                </Card>
                <Card>
                  <p className="text-sm font-semibold text-muted">Still owed</p>
                  <p className="mt-1 text-2xl font-bold text-ink">
                    {money(data.total_outstanding)}
                  </p>
                  <p className="mt-1 text-xs text-muted">On all sales, however old.</p>
                  {Number(data.owed_without_due_date) > 0 ? (
                    <p className="mt-1 text-xs text-muted">
                      {money(data.owed_without_due_date)} of it has no date agreed.
                    </p>
                  ) : null}
                </Card>
                <Card>
                  <p className="text-sm font-semibold text-muted">Late</p>
                  <p
                    className={`mt-1 text-2xl font-bold ${Number(data.total_overdue) > 0 ? 'text-danger' : 'text-ink'}`}
                  >
                    {money(data.total_overdue)}
                  </p>
                  <p className="mt-1 text-xs text-muted">
                    {data.overdue_sales === 0
                      ? 'Nothing is past its date.'
                      : data.overdue_sales === 1
                        ? 'In one sale past its date.'
                        : `In ${data.overdue_sales} sales past their date.`}
                  </p>
                </Card>
              </div>

              {data.items.length === 0 ? (
                <Empty
                  title="No sales"
                  hint="No sale in these dates or still owed from before matches the filter."
                />
              ) : (
                <Card padded={false}>
                  <Table caption="Sales and what has been paid">
                    <thead>
                      <tr>
                        <th scope="col" className={TH}>
                          Buyer
                        </th>
                        {showStation ? (
                          <th scope="col" className={TH}>
                            Station
                          </th>
                        ) : null}
                        <th scope="col" className={TH}>
                          Sold
                        </th>
                        <th scope="col" className={`${TH} text-right`}>
                          Amount
                        </th>
                        <th scope="col" className={`${TH} text-right`}>
                          Paid
                        </th>
                        <th scope="col" className={`${TH} text-right`}>
                          Owed
                        </th>
                        <th scope="col" className={TH}>
                          Due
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
                      {data.items.map((s) => (
                        <tr key={s.id}>
                          <th scope="row" className={`${TD} font-semibold text-ink`}>
                            {s.buyer}
                            <span className="block font-mono text-xs font-normal text-muted">
                              {s.reference ?? '—'}
                            </span>
                          </th>
                          {showStation ? (
                            <td className={TD}>{stationName[s.facility_id] ?? '—'}</td>
                          ) : null}
                          <td className={TD}>
                            {new Date(s.at).toLocaleDateString()}
                            <span className="block text-xs text-muted">{kgText(s.total_kg)}</span>
                          </td>
                          <td className={`${TD} text-right`}>{money(s.amount)}</td>
                          <td className={`${TD} text-right`}>{money(s.paid)}</td>
                          <td className={`${TD} text-right font-semibold text-ink`}>
                            {money(s.outstanding)}
                          </td>
                          <td className={TD}>
                            {s.due_on ? <span className="block">{s.due_on}</span> : null}
                            {dueText(s) ? (
                              <Tag kind={dueText(s)!.tone}>{dueText(s)!.text}</Tag>
                            ) : s.status === 'paid' ? (
                              '—'
                            ) : null}
                          </td>
                          <td className={TD}>
                            <Tag kind={saleTone(s.status)}>{labelFor(SALE_STATUSES, s.status)}</Tag>
                          </td>
                          <td className={`${TD} whitespace-nowrap`}>
                            <Button
                              variant="ghost"
                              onPress={() => setOpen(open === s.id ? null : s.id)}
                            >
                              {open === s.id ? 'Hide' : 'Open'}
                            </Button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </Table>
                </Card>
              )}

              {opened ? (
                <Sale
                  sale={opened}
                  canRecord={canRecordAt(opened.facility_id)}
                  canAgreeDate={canAgreeDateAt(opened.facility_id)}
                  money={money}
                  advances={advances.value}
                  onChanged={() => {
                    setFailure('');
                    sales.reload();
                    advances.reload();
                  }}
                  onFailure={setFailure}
                  failure={failure}
                />
              ) : null}
            </>
          )}
        </div>
      )}
    </>
  );
}

/** One sale with every payment made against it, and the means to add or cancel one. */
function Sale({
  sale,
  canRecord,
  canAgreeDate,
  money,
  onChanged,
  onFailure,
  failure,
  advances,
}: {
  sale: StockReceivable;
  canRecord: boolean;
  /** Whether the date the buyer is to pay by may be agreed or changed. */
  canAgreeDate: boolean;
  money: (v: string) => string;
  onChanged: () => void;
  onFailure: (message: string) => void;
  /** The last failure, shown inside the dialog while it is open. */
  failure: string;
  /** Advances from buyers that still hold money, to apply to the sale. */
  advances: BuyerAdvance[];
}) {
  const [recording, setRecording] = useState(false);
  const [dating, setDating] = useState(false);
  const closeDating = () => {
    setDating(false);
    onFailure('');
  };
  const closePayment = () => {
    setRecording(false);
    onFailure('');
  };
  const [cancelling, setCancelling] = useState<string | null>(null);
  const [slipsFor, setSlipsFor] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const slipCounts = useSlipCounts(
    sale.payments.map((p) => ({ type: 'sale_payment' as const, id: p.id })),
  );

  const cancel = async (id: string, reason: string) => {
    setBusy(true);
    onFailure('');
    try {
      await api.post(`/stock/sale-payments/${id}/void`, { reason });
      setCancelling(null);
      onChanged();
    } catch (e) {
      onFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card heading={`${sale.buyer} · ${money(sale.amount)}`}>
      <div className="flex flex-col gap-4">
        {sale.payments.length === 0 ? (
          <p className="text-sm text-muted">Nothing has been paid on this sale yet.</p>
        ) : (
          <Table caption="Payments on this sale">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Received
                </th>
                <th scope="col" className={TH}>
                  How
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Amount
                </th>
                <th scope="col" className={TH}>
                  Recorded by
                </th>
                <th scope="col" className={TH}>
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {sale.payments.map((p) => (
                <tr key={p.id} className={p.voided_at ? 'text-muted line-through' : ''}>
                  <td className={TD}>{new Date(p.received_at).toLocaleString()}</td>
                  <td className={TD}>
                    {labelFor(SALE_PAYMENT_SHOWN, p.method)}
                    {p.reference ? (
                      <span className="block font-mono text-xs">{p.reference}</span>
                    ) : null}
                  </td>
                  <td className={`${TD} text-right`}>{money(p.amount)}</td>
                  <td className={TD}>
                    {p.recorded_by ?? '—'}
                    {p.voided_at ? (
                      <span className="block text-xs no-underline">
                        Cancelled by {p.voided_by ?? 'someone'}: {p.void_reason}
                      </span>
                    ) : null}
                  </td>
                  <td className={`${TD} whitespace-nowrap`}>
                    {p.method === 'advance' ? null : (
                      <SlipButton
                        count={slipCounts.value[p.id] ?? 0}
                        canAttach={canRecord}
                        title={`the payment of ${money(p.amount)}`}
                        onPress={() => setSlipsFor(p.id)}
                      />
                    )}
                    {canRecord && !p.voided_at ? (
                      <Button variant="ghost" onPress={() => setCancelling(p.id)}>
                        Cancel
                        <span className="sr-only"> this payment of {money(p.amount)}</span>
                      </Button>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}

        {slipsFor ? (
          <SlipsDialog
            ownerType="sale_payment"
            ownerId={slipsFor}
            title={`Payment on the sale to ${sale.buyer}`}
            canAttach={canRecord}
            onChanged={slipCounts.reload}
            onClose={() => setSlipsFor(null)}
          />
        ) : null}

        {cancelling ? (
          <Confirm
            title="Cancel this payment?"
            detail="It stays on the sale, marked as cancelled, and no longer counts as money received."
            confirmLabel="Cancel payment"
            reasonLabel="Why was it recorded wrongly?"
            danger
            busy={busy}
            onConfirm={(reason) => cancel(cancelling, reason)}
            onCancel={() => setCancelling(null)}
          />
        ) : null}

        {canTakePayment(sale) ? (
          <p className="text-sm text-muted">
            {sale.due_on
              ? `Payment is due by ${sale.due_on}.`
              : 'No date has been agreed for payment.'}
          </p>
        ) : null}
        {canRecord && canTakePayment(sale) ? (
          <div className="flex flex-wrap gap-2">
            <Button
              onPress={() => {
                onFailure('');
                setRecording(true);
              }}
            >
              Record a payment
            </Button>
            {canAgreeDate ? (
              <Button
                variant="secondary"
                onPress={() => {
                  onFailure('');
                  setDating(true);
                }}
              >
                {sale.due_on ? 'Change the due date' : 'Agree a due date'}
              </Button>
            ) : null}
          </div>
        ) : null}
        {!canRecord && canAgreeDate && canTakePayment(sale) ? (
          <div>
            <Button
              variant="secondary"
              onPress={() => {
                onFailure('');
                setDating(true);
              }}
            >
              {sale.due_on ? 'Change the due date' : 'Agree a due date'}
            </Button>
          </div>
        ) : null}

        {dating ? (
          <Modal
            label="Agree when it is to be paid"
            size="md"
            error={failure}
            onClose={closeDating}
          >
            <ModalBody title={`When is ${sale.buyer} to pay?`}>
              <DueDateForm
                sale={sale}
                onClose={closeDating}
                onFailure={onFailure}
                onSaved={() => {
                  setDating(false);
                  onChanged();
                }}
              />
            </ModalBody>
          </Modal>
        ) : null}
        {!canRecord && canTakePayment(sale) ? (
          <p className="text-sm text-muted">
            Recording a payment needs the stock.payment.record permission, which you do not hold.
          </p>
        ) : null}

        {recording ? (
          <Modal label="Record a payment" size="md" error={failure} onClose={closePayment}>
            <ModalBody title={`Record a payment · ${sale.buyer}`}>
              <PaymentForm
                sale={sale}
                advances={advances}
                money={money}
                onClose={closePayment}
                onRecorded={(_amount, slipWarning) => {
                  setRecording(false);
                  onChanged();
                  if (slipWarning)
                    onFailure(
                      `The payment was recorded, but the slip was not attached (${slipWarning}). Open the payment and attach it again.`,
                    );
                }}
                onFailure={onFailure}
              />
            </ModalBody>
          </Modal>
        ) : null}
      </div>
    </Card>
  );
}
