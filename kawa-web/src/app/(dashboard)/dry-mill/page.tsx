'use client';

import Link from 'next/link';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { ClientLots } from '@/components/dry-mill/client-lots';
import { History } from '@/components/dry-mill/history';
import { Holdings } from '@/components/dry-mill/holdings';
import { Incoming } from '@/components/dry-mill/incoming';
import { MillingModal } from '@/components/dry-mill/milling-modal';
import { ReceiveModal } from '@/components/dry-mill/receive-modal';
import { SaleModal } from '@/components/dry-mill/sale-modal';
import { Sales } from '@/components/dry-mill/sales';
import { Screens } from '@/components/dry-mill/screens';
import { Stat } from '@/components/oversight/stat';
import { Button, LinkButton } from '@/components/ui/button';
import { Banner, Empty, Loading, PageHeader } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { Tabs } from '@/components/ui/tabs';
import { api } from '@/lib/api';
import { millHoldings, overallOutturn } from '@/lib/dry-mill';
import type {
  DryMill,
  DryMillIncoming,
  DryMillScreen,
  Facility,
  MillingLot,
  StockOutRequest,
} from '@/lib/models';
import { kilos } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

import { AddSiteModal } from '../sites/add-site-modal';

export default function DryMillPage() {
  const session = useSession();
  if (!session.hasDryMill) {
    return <Banner kind="warn">This organization is not registered as having a dry mill.</Banner>;
  }
  return (
    <Guard permissions={['drymill.read']}>
      <DryMills />
    </Guard>
  );
}

/** The dry mills the user may see; one is shown at a time. */
function DryMills() {
  const { can } = useSession();
  const canManage = can('facility.manage');
  const [chosen, setChosen] = useState('');
  const [adding, setAdding] = useState(false);
  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const all = sites.value.filter((f) => f.type === 'dry_mill' && can('drymill.read', f.id));
  const mills = all.filter((f) => f.status === 'active');
  const inactive = all.filter((f) => f.status !== 'active');
  const mill = mills.find((m) => m.id === chosen) ?? mills[0];

  return (
    <>
      <PageHeader
        title={mill ? mill.name : 'Dry mill'}
        subtitle="Receive parchment from the washing stations, mill it, and sell the coffee."
      >
        {mills.length > 1 && mill ? (
          <Select
            aria-label="Dry mill"
            className="min-w-48 rounded-field border border-line bg-white px-3 py-2 text-sm font-semibold text-ink"
            value={mill.id}
            onChange={setChosen}
            options={mills.map((m) => ({ value: m.id, label: m.name }))}
          />
        ) : null}
        {canManage && mill ? (
          <LinkButton href={`/sites/edit?id=${mill.id}`} variant="secondary">
            Edit
          </LinkButton>
        ) : null}
        {canManage ? (
          <Button variant="ghost" onPress={() => setAdding(true)}>
            Add dry mill
          </Button>
        ) : null}
      </PageHeader>
      {adding ? (
        <AddSiteModal
          kind="dry_mill"
          sites={sites.value}
          onClose={() => setAdding(false)}
          onSaved={() => {
            setAdding(false);
            sites.reload();
          }}
        />
      ) : null}
      {canManage && inactive.length > 0 ? (
        <ul aria-label="Inactive dry mills" className="mb-4 flex flex-col gap-1 text-sm text-muted">
          {inactive.map((f) => (
            <li key={f.id}>
              {f.name} is inactive.{' '}
              <Link href={`/sites/edit?id=${f.id}`} className="font-semibold underline">
                Edit<span className="sr-only"> {f.name}</span>
              </Link>
            </li>
          ))}
        </ul>
      ) : null}
      {sites.isLoading ? (
        <Loading />
      ) : sites.error ? (
        <Banner kind="danger">{errorMessage(sites.error)}</Banner>
      ) : !mill ? (
        <Empty
          title="No active dry mill"
          hint="Add a dry mill. A washing station can then send coffee to it."
        />
      ) : (
        <Mill key={mill.id} facility={mill} />
      )}
    </>
  );
}

type TabId = 'receive' | 'stock' | 'sales' | 'clients' | 'history' | 'screens';

function Mill({ facility }: { facility: Facility }) {
  const { can } = useSession();
  const mayRecord = can('drymill.record', facility.id);
  const [receiving, setReceiving] = useState<DryMillIncoming | null>(null);
  const [milling, setMilling] = useState(false);
  const [selling, setSelling] = useState(false);
  /** What the last sale form said when it was saved. */
  const [done, setDone] = useState('');
  /** The tab chosen; until then, the one with something to do. */
  const [picked, setTab] = useState<TabId | null>(null);
  const data = useResource<DryMill>(
    () => api.get<DryMill>('/dry-mill', { facility_id: facility.id }),
    { stock: [], incoming: [], documents: [] },
    [facility.id],
  );
  const screens = useResource<DryMillScreen[]>(
    () => api.items<DryMillScreen>('/dry-mill/screens'),
    [],
    [],
  );
  const lots = useResource<MillingLot[]>(
    () => api.items<MillingLot>('/dry-mill/lots', { facility_id: facility.id }),
    [],
    [facility.id],
  );
  const openLots = lots.value.filter(
    (l) => l.status === 'received' || l.status === 'screened',
  ).length;
  const maySeeStock = can('stock.read', facility.id);
  const requests = useResource<StockOutRequest[]>(
    () =>
      maySeeStock
        ? api.items<StockOutRequest>('/stock/out-requests', { facility_id: facility.id })
        : Promise.resolve([]),
    [],
    [facility.id, maySeeStock],
  );
  const sales = requests.value.filter((r) => r.purpose === 'sale');
  const waitingSales = sales.filter((r) => r.status === 'pending').length;
  const saved = () => {
    setReceiving(null);
    setMilling(false);
    data.reload();
  };
  if (data.isLoading) return <Loading />;
  if (data.error) return <Banner kind="danger">{errorMessage(data.error)}</Banner>;

  const { stock, incoming, documents } = data.value;
  const held = millHoldings(stock);
  const toMill = held.parchment.filter((s) => Number(s.kg) > 0);
  const noScreen =
    !screens.isLoading && !screens.error && !screens.value.some((s) => s.status === 'active');
  const waitingKg = incoming.flatMap((t) => t.lines).reduce((n, l) => n + Number(l.kg), 0);
  const tab: TabId = picked ?? (incoming.length > 0 ? 'receive' : 'stock');

  return (
    <div className="flex flex-col gap-5">
      <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Stat
          label="Waiting to be received"
          value={kilos(String(waitingKg))}
          hint={`${incoming.length} ${incoming.length === 1 ? 'transfer' : 'transfers'}`}
        />
        <Stat label="Parchment to mill" value={kilos(String(held.parchmentKg))} />
        <Stat label="Green coffee" value={kilos(String(held.greenKg))} />
        <Stat
          label="Out-turn"
          value={overallOutturn(documents) ?? '—'}
          hint="Of the latest millings"
        />
      </dl>

      <div className="flex flex-wrap items-center gap-2">
        {mayRecord ? (
          <Button onPress={() => setMilling(true)} disabled={toMill.length === 0 || noScreen}>
            Weigh into screens
          </Button>
        ) : null}
        {can('stock.move', facility.id) ? (
          <Button
            variant="secondary"
            disabled={!stock.some((l) => Number(l.kg) > 0)}
            onPress={() => {
              setDone('');
              setSelling(true);
            }}
          >
            Sell coffee
          </Button>
        ) : null}
        {mayRecord && noScreen ? (
          <p className="text-sm text-warn" role="status">
            Register a screen before weighing.{' '}
            <button
              type="button"
              className="font-semibold underline"
              onClick={() => setTab('screens')}
            >
              Go to Screens
            </button>
          </p>
        ) : mayRecord && toMill.length === 0 ? (
          <p className="text-sm text-muted">There is no parchment to weigh into screens yet.</p>
        ) : null}
      </div>

      {done ? <Banner kind="ok">{done}</Banner> : null}

      <Tabs
        label="Dry mill"
        value={tab}
        onChange={(id) => setTab(id as TabId)}
        items={[
          {
            id: 'receive',
            label: 'Receive',
            count: incoming.length > 0 ? incoming.length : undefined,
            content: (
              <Incoming transfers={incoming} mayRecord={mayRecord} onReceive={setReceiving} />
            ),
          },
          { id: 'stock', label: 'Stock', content: <Holdings stock={stock} /> },
          ...(maySeeStock
            ? [
                {
                  id: 'sales',
                  label: 'Sales',
                  count: waitingSales > 0 ? waitingSales : undefined,
                  content: requests.error ? (
                    <Banner kind="danger">{errorMessage(requests.error)}</Banner>
                  ) : (
                    <Sales sales={sales} facilityId={facility.id} />
                  ),
                },
              ]
            : []),
          {
            id: 'clients',
            label: 'Clients’ coffee',
            count: openLots > 0 ? openLots : undefined,
            content: <ClientLots facilityId={facility.id} lots={lots} />,
          },
          {
            id: 'history',
            label: 'History',
            content: (
              <History
                documents={documents}
                mayCorrect={can('drymill.correct', facility.id)}
                onChanged={data.reload}
              />
            ),
          },
          {
            id: 'screens',
            label: 'Screens',
            content: <Screens mayRecord={mayRecord} screens={screens} />,
          },
        ]}
      />

      {selling ? (
        <SaleModal
          facilityId={facility.id}
          stock={stock}
          onClose={() => setSelling(false)}
          onDone={(message) => {
            setSelling(false);
            setDone(message);
            setTab('sales');
            requests.reload();
          }}
        />
      ) : null}
      {receiving ? (
        <ReceiveModal
          facilityId={facility.id}
          transfer={receiving}
          onClose={() => setReceiving(null)}
          onSaved={saved}
        />
      ) : null}
      {milling ? (
        <MillingModal
          facilityId={facility.id}
          parchment={toMill}
          onClose={() => setMilling(false)}
          onSaved={saved}
        />
      ) : null}
    </div>
  );
}
