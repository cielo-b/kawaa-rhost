'use client';

import { MoveForm } from '@/app/(dashboard)/stock/move-form';
import { Modal } from '@/components/ui/modal';
import { api } from '@/lib/api';
import type { DryMillLine, StockCarrier } from '@/lib/models';
import { useResource } from '@/lib/resource';

/** Records a sale of what the mill holds. It waits for approval before the coffee leaves. */
export function SaleModal({
  facilityId,
  stock,
  onClose,
  onDone,
}: {
  facilityId: string;
  stock: DryMillLine[];
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const carriers = useResource<StockCarrier[]>(
    () => api.items<StockCarrier>('/stock/carriers', { facility_id: facilityId }),
    [],
    [facilityId],
  );
  return (
    <Modal label="Sell coffee" onClose={onClose}>
      <MoveForm
        mode="out"
        facilityId={facilityId}
        destinations={[]}
        grades={[]}
        carriers={carriers.value}
        sellFrom={stock}
        onClose={onClose}
        onDone={onDone}
      />
    </Modal>
  );
}
