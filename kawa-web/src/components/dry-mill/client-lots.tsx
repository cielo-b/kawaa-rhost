'use client';

import { useState } from 'react';

import { CancelModal } from '@/components/cancel-modal';
import type { MenuAction } from '@/components/ui/action-menu';
import { Button } from '@/components/ui/button';
import { Banner, Empty, Loading } from '@/components/ui/layout';
import type { Resource } from '@/lib/resource';
import { NO_LOT_FILTERS, filterLots, lotActions, totalOwed } from '@/lib/milling';
import type { MillingLot } from '@/lib/models';
import { money } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useSession } from '@/lib/session';

import { LotDetails } from './lot-details';
import { LotFilterBar } from './lot-filters';
import { PayLot, ReceiveLot, ReleaseLot, ScreenLot } from './lot-modals';
import { LotsTable } from './lots-table';

type Open =
  | { form: 'receive' }
  | { form: 'view' | 'screen' | 'pay' | 'release'; lot: MillingLot }
  | { form: 'cancel'; title: string; detail: string; path: string }
  | null;

/** Coffee brought in by others to be screened for a fee. It never joins the mill's own stock. */
export function ClientLots({
  facilityId,
  lots,
}: {
  facilityId: string;
  lots: Resource<MillingLot[]>;
}) {
  const { can } = useSession();
  const at = (code: string) => can(code, facilityId);
  const [open, setOpen] = useState<Open>(null);
  const [filters, setFilters] = useState(NO_LOT_FILTERS);
  const close = () => setOpen(null);
  const saved = () => {
    close();
    lots.reload();
  };

  if (lots.isLoading) return <Loading />;
  if (lots.error) return <Banner kind="danger">{errorMessage(lots.error)}</Banner>;
  const owed = totalOwed(lots.value);
  const currency = lots.value[0]?.currency ?? '';
  const shown = filterLots(lots.value, filters);
  const menu = (lot: MillingLot): MenuAction[] => {
    const allowed = lotActions(lot, at);
    const list: MenuAction[] = [
      { label: 'View details', onSelect: () => setOpen({ form: 'view', lot }) },
    ];
    if (allowed.screen)
      list.push({ label: 'Weigh into screens', onSelect: () => setOpen({ form: 'screen', lot }) });
    if (allowed.pay)
      list.push({ label: 'Record payment', onSelect: () => setOpen({ form: 'pay', lot }) });
    if (allowed.release)
      list.push({
        label: allowed.release === 'credit' ? 'Release on credit' : 'Release',
        onSelect: () => setOpen({ form: 'release', lot }),
      });
    if (allowed.cancel)
      list.push({
        label: 'Cancel lot',
        danger: true,
        onSelect: () =>
          setOpen({
            form: 'cancel',
            title: `Cancel ${lot.number}`,
            detail:
              'Its bill leaves the books. Payments must be cancelled first, and whoever received it cannot cancel it.',
            path: `/dry-mill/lots/${lot.id}/cancel`,
          }),
      });
    return list;
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted">
          Coffee brought by others to be screened. It stays theirs.
          {owed > 0 ? ` Owed to the mill: ${money(String(owed), currency)}.` : ''}
        </p>
        {at('drymill.record') ? (
          <Button onPress={() => setOpen({ form: 'receive' })}>Receive a client’s coffee</Button>
        ) : null}
      </div>
      {lots.value.length === 0 ? (
        <Empty
          title="No client coffee yet"
          hint="Set the screening fee on the Prices page, then receive a client’s parchment here."
        />
      ) : (
        <>
          <LotFilterBar value={filters} onChange={setFilters} />
          <p className="text-sm text-muted" role="status">
            {shown.length} of {lots.value.length} lots
          </p>
          {shown.length === 0 ? (
            <Empty title="No lot matches" hint="Try a different search or clear the filters." />
          ) : (
            <LotsTable lots={shown} actions={menu} />
          )}
        </>
      )}
      {open?.form === 'view' ? (
        <LotDetails
          lot={open.lot}
          onClose={close}
          {...(at('stock.payment.record')
            ? {
                onCancelPayment: (id: string) =>
                  setOpen({
                    form: 'cancel',
                    title: `Cancel a payment on ${open.lot.number}`,
                    detail: 'The money is owed again and the books are put back.',
                    path: `/dry-mill/payments/${id}/void`,
                  }),
              }
            : {})}
        />
      ) : null}
      {open?.form === 'cancel' ? (
        <CancelModal
          title={open.title}
          detail={open.detail}
          path={open.path}
          onClose={close}
          onDone={saved}
        />
      ) : null}
      {open?.form === 'receive' ? (
        <ReceiveLot facilityId={facilityId} onClose={close} onSaved={saved} />
      ) : null}
      {open?.form === 'screen' ? (
        <ScreenLot lot={open.lot} onClose={close} onSaved={saved} />
      ) : null}
      {open?.form === 'pay' ? <PayLot lot={open.lot} onClose={close} onSaved={saved} /> : null}
      {open?.form === 'release' ? (
        <ReleaseLot lot={open.lot} onClose={close} onSaved={saved} />
      ) : null}
    </div>
  );
}
