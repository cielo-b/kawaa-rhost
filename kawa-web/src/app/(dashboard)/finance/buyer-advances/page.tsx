'use client';

import { AdvancesPanel } from './advances-panel';

import { Guard } from '@/components/guards';
import { PageHeader } from '@/components/ui/layout';

export default function BuyerAdvancesPage() {
  return (
    <Guard orgWide permissions={['stock.payment.record', 'ledger.view']}>
      <PageHeader
        title="Buyer advances"
        subtitle="Money buyers paid before there was a priced sale. It is held for them until it is applied to a sale or given back."
      />
      <AdvancesPanel />
    </Guard>
  );
}
