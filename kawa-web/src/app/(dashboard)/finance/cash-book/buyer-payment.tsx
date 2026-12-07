'use client';

import { useState } from 'react';

import { AdvanceForm } from '../buyer-advances/advance-form';
import { PaymentForm } from '../station-sales/payment-form';

import { Banner, Loading } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import type { BuyerAdvance, Facility, StockReceivables } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

type Mode = 'sale' | 'advance';

const SELECT_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink';

/**
 * Money a buyer paid, recorded from the cash book.
 *
 * A buyer's debt is kept sale by sale, so this does not post a free-standing cash in. It records the
 * payment against the sale it settles, or, when the buyer paid before the coffee was priced, as an advance
 * held for them until there is a sale. Both go through the same API as the Sales page, so the sale shows
 * paid, the advance shows what is left, and the money appears on the cash book statement.
 *
 * Render it inside a `Modal`.
 */
export function BuyerPayment({
  onDone,
  onClose,
  onFailure,
}: {
  onDone: (message: string) => void;
  onClose: () => void;
  onFailure: (message: string) => void;
}) {
  const user = useSession();
  const [mode, setMode] = useState<Mode>('sale');
  const [stationId, setStationId] = useState('');
  const [saleId, setSaleId] = useState('');

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const stations = facilities.value.filter(
    (f) => f.type === 'washing_station' && user.can('stock.payment.record', f.id),
  );
  const station = stations.find((s) => s.id === stationId) ?? stations[0] ?? null;

  const sales = useResource<StockReceivables | null>(
    () => {
      if (!station) return Promise.resolve(null);
      const { from, to } = lastDays(365);
      return api.get<StockReceivables>('/stock/receivables', {
        facility_id: station.id,
        from,
        to,
        status: 'open',
      });
    },
    null,
    [station?.id],
  );
  const advances = useResource<BuyerAdvance[]>(
    () => api.items<BuyerAdvance>('/buyer-advances', { status: 'open' }),
    [],
    [],
  );

  const open = sales.value?.items ?? [];
  const sale = open.find((s) => s.id === saleId) ?? open[0] ?? null;
  const money = (v: string) => `${formatPrice(v, 'RWF')} RWF`;

  const modePicker = (
    <section className="flex flex-col gap-4 p-5 pb-0">
      <h2 className="text-base font-bold text-ink">Payment from a buyer</h2>
      <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
        What is the money for
        <Select
          value={mode}
          className={SELECT_CLASS}
          onChange={(v) => {
            onFailure('');
            setMode(v as Mode);
          }}
          options={[
            { value: 'sale', label: 'A sale that has been priced' },
            { value: 'advance', label: 'In advance, before there is a priced sale' },
          ]}
        />
      </label>
    </section>
  );

  if (mode === 'advance') {
    return (
      <>
        {modePicker}
        <section className="p-5">
          <AdvanceForm
            onClose={onClose}
            onFailure={onFailure}
            onRecorded={(a, slipWarning) =>
              onDone(
                `${formatPrice(a.amount, a.currency)} from ${a.buyer} is held for them. Apply it to a sale when it is priced.${
                  slipWarning
                    ? ` The slip was not attached (${slipWarning}); open it and attach it again.`
                    : ''
                }`,
              )
            }
          />
        </section>
      </>
    );
  }

  if (facilities.isLoading || sales.isLoading) {
    return (
      <>
        {modePicker}
        <section className="p-5">
          <Loading label="Looking for sales waiting for payment…" />
        </section>
      </>
    );
  }
  if (facilities.error || sales.error) {
    return (
      <>
        {modePicker}
        <section className="p-5">
          <Banner kind="danger">{errorMessage(facilities.error ?? sales.error)}</Banner>
        </section>
      </>
    );
  }
  if (!station || !sale) {
    return (
      <>
        {modePicker}
        <section className="p-5">
          <Banner kind="info">
            {station
              ? 'No priced sale is waiting for payment. If the buyer is paying before the coffee is priced, choose “In advance” above.'
              : 'You cannot record buyers’ payments at any washing station. You can still record an advance.'}
          </Banner>
        </section>
      </>
    );
  }

  return (
    <>
      {modePicker}
      <section className="flex flex-col gap-4 p-5 pb-0">
        {stations.length > 1 ? (
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            Station
            <Select
              value={station.id}
              className={SELECT_CLASS}
              onChange={(v) => {
                setStationId(v);
                setSaleId('');
              }}
              options={stations.map((s) => ({ value: s.id, label: s.name }))}
            />
          </label>
        ) : null}
        <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
          Sale
          <Select
            value={sale.id}
            className={SELECT_CLASS}
            onChange={setSaleId}
            options={open.map((s) => ({
              value: s.id,
              label: `${s.buyer} · ${new Date(s.at).toLocaleDateString()} · owed ${money(s.outstanding)}`,
              hint: s.reference ?? undefined,
            }))}
          />
        </label>
      </section>
      <section className="p-5">
        <PaymentForm
          key={sale.id}
          sale={sale}
          advances={advances.value}
          money={money}
          onClose={onClose}
          onFailure={onFailure}
          onRecorded={(amount, slipWarning) =>
            onDone(
              `${formatPrice(amount, sale.currency)} from ${sale.buyer} was recorded against the sale.${
                slipWarning
                  ? ` The slip was not attached (${slipWarning}); open it and attach it again.`
                  : ''
              }`,
            )
          }
        />
      </section>
    </>
  );
}
