'use client';

import { ActionMenu, type MenuAction } from '@/components/ui/action-menu';
import { Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { LOT_STATUS } from '@/lib/milling';
import type { MillingLot } from '@/lib/models';
import { kilos, money } from '@/lib/oversight';

const TONE: Record<string, 'warn' | 'info' | 'ok' | 'danger'> = {
  cancelled: 'danger',
  received: 'warn',
  screened: 'info',
  released: 'ok',
};

const NUM = `${TD} text-right whitespace-nowrap`;

/** Clients' lots, one to a row. What can be done to each is the caller's to say. */
export function LotsTable({
  lots,
  actions,
}: {
  lots: MillingLot[];
  actions: (lot: MillingLot) => MenuAction[];
}) {
  return (
    <Table caption="Client coffee">
      <thead>
        <tr>
          <th scope="col" className={TH}>
            Lot
          </th>
          <th scope="col" className={TH}>
            Client
          </th>
          {['Received', 'Screened', 'Fee', 'Paid', 'Owed'].map((h) => (
            <th key={h} scope="col" className={`${TH} text-right`}>
              {h}
            </th>
          ))}
          <th scope="col" className={TH}>
            Status
          </th>
          <th scope="col" className={TH}>
            <span className="sr-only">Actions</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {lots.map((lot) => {
          const m = (v: string) => money(v, lot.currency);
          const details = [lot.client_contact, lot.client_work_address].filter(Boolean);
          return (
            <tr key={lot.id}>
              <th scope="row" className={`${TD} whitespace-nowrap`}>
                <span className="font-semibold text-ink">{lot.number}</span>
                <span className="block text-xs font-normal text-muted">
                  {new Date(lot.received_at).toLocaleDateString()}
                </span>
              </th>
              <td className={TD}>
                <span className="font-semibold text-ink">{lot.client_name}</span>
                {details.length > 0 ? (
                  <span className="block text-xs text-muted">{details.join(' · ')}</span>
                ) : null}
              </td>
              <td className={NUM}>{kilos(lot.received_kg)}</td>
              <td className={NUM}>{lot.screened_kg ? kilos(lot.screened_kg) : '—'}</td>
              <td className={NUM}>{m(lot.amount)}</td>
              <td className={NUM}>{m(lot.paid)}</td>
              <td className={NUM}>{m(lot.balance)}</td>
              <td className={TD}>
                <Tag kind={TONE[lot.status] ?? 'info'}>{LOT_STATUS[lot.status] ?? lot.status}</Tag>
              </td>
              <td className={TD}>
                <ActionMenu label={`Actions for ${lot.number}`} actions={actions(lot)} />
              </td>
            </tr>
          );
        })}
      </tbody>
    </Table>
  );
}
