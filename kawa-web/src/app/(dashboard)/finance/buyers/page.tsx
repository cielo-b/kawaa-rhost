'use client';

import { useState } from 'react';

import { AdvancesPanel } from '../buyer-advances/advances-panel';
import { BuyerForm } from './buyer-form';
import { Statement } from './statement';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { Tabs } from '@/components/ui/tabs';
import { api } from '@/lib/api';
import type { BuyerSummary } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

const FIELD_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';
const CURRENCY = 'RWF';

export default function BuyersPage() {
  return (
    <Guard orgWide permissions={['stock.payment.record', 'ledger.view']}>
      <PageHeader
        title="Buyers"
        subtitle="What each buyer owes for coffee sold on credit, when it is due, and the money they hold with us in advance."
      />
      <Buyers />
    </Guard>
  );
}

function Buyers() {
  const [tab, setTab] = useState('owed');
  return (
    <Tabs
      label="Buyers"
      value={tab}
      onChange={setTab}
      items={[
        { id: 'owed', label: 'Who owes us', content: <Owed /> },
        { id: 'advances', label: 'Advances', content: <AdvancesPanel /> },
      ]}
    />
  );
}

function Owed() {
  const [search, setSearch] = useState('');
  const [onlyOwing, setOnlyOwing] = useState(true);
  const [viewing, setViewing] = useState<string | null>(null);
  const [editing, setEditing] = useState<BuyerSummary | 'new' | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);
  const [done, setDone] = useState('');
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);

  const buyers = useResource<BuyerSummary[]>(
    () => api.items<BuyerSummary>('/buyers', search.trim() ? { search: search.trim() } : {}),
    [],
    [search],
  );
  const remove = async (b: BuyerSummary) => {
    if (!b.id) return;
    setBusy(true);
    setFailure('');
    try {
      await api.delete(`/buyers/${b.id}`);
      setRemoving(null);
      setDone(`${b.buyer} was removed from the list.`);
      buyers.reload();
    } catch (e) {
      setRemoving(null);
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const shown = onlyOwing ? buyers.value.filter((b) => b.owed !== '0') : buyers.value;
  const sum = (pick: (b: BuyerSummary) => string) =>
    buyers.value.reduce((t, b) => t + Number(pick(b)), 0);
  const money = (v: string | number) => `${formatPrice(String(v), CURRENCY)} ${CURRENCY}`;

  return (
    <div className="mt-4 flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted">
          Add a buyer before you sell to them, so they can be chosen when coffee is sold.
        </p>
        <Button
          onPress={() => {
            setDone('');
            setFailure('');
            setEditing('new');
          }}
        >
          Add a buyer
        </Button>
      </div>
      {done ? <Banner kind="ok">{done}</Banner> : null}
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      <div className="grid gap-4 sm:grid-cols-3">
        <Card>
          <p className="text-sm font-semibold text-muted">Owed to us</p>
          <p className="mt-1 text-2xl font-bold text-ink">{money(sum((b) => b.owed))}</p>
        </Card>
        <Card>
          <p className="text-sm font-semibold text-muted">Late</p>
          <p className="mt-1 text-2xl font-bold text-danger">{money(sum((b) => b.overdue))}</p>
        </Card>
        <Card>
          <p className="text-sm font-semibold text-muted">Held for buyers in advance</p>
          <p className="mt-1 text-2xl font-bold text-ink">{money(sum((b) => b.advances_held))}</p>
        </Card>
      </div>

      <Card>
        <div className="flex flex-wrap items-end gap-4">
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            Find a buyer
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className={FIELD_CLASS}
            />
          </label>
          <label className="flex items-center gap-2 pb-2.5 text-sm font-semibold text-ink">
            <input
              type="checkbox"
              checked={onlyOwing}
              onChange={(e) => setOnlyOwing(e.target.checked)}
            />
            Only those who owe
          </label>
        </div>
      </Card>

      {buyers.error ? <Banner kind="danger">{errorMessage(buyers.error)}</Banner> : null}

      {buyers.isLoading && buyers.value.length === 0 ? (
        <Loading label="Loading the buyers…" />
      ) : shown.length === 0 ? (
        <Empty
          title="No buyers to show"
          hint={
            onlyOwing && buyers.value.length > 0
              ? 'Nobody owes anything now. Untick "Only those who owe" to see every buyer.'
              : 'Add a buyer above, or one appears here once coffee is sold to them.'
          }
        />
      ) : (
        <Table caption="Buyers and what they owe">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Buyer
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Sold
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Paid
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Owes
              </th>
              <th scope="col" className={TH}>
                Next due
              </th>
              <th scope="col" className={`${TH} text-right`}>
                In advance
              </th>
              <th scope="col" className={TH}>
                <span className="sr-only">Statement</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((b) => (
              <tr key={b.buyer}>
                <th scope="row" className={`${TD} font-semibold`}>
                  {b.buyer}
                  <span className="ml-2 text-xs font-normal text-muted">
                    {b.sales === 1 ? '1 sale' : `${b.sales} sales`}
                  </span>
                  {b.contact ? (
                    <span className="block text-xs font-normal text-muted">{b.contact}</span>
                  ) : null}
                </th>
                <td className={`${TD} text-right`}>{money(b.sold)}</td>
                <td className={`${TD} text-right`}>{money(b.paid)}</td>
                <td className={`${TD} text-right font-semibold`}>
                  {money(b.owed)}
                  {b.overdue !== '0' ? (
                    <span className="ml-2">
                      <Tag kind="danger">{money(b.overdue)} late</Tag>
                    </span>
                  ) : null}
                </td>
                <td className={TD}>{b.next_due_on ?? ''}</td>
                <td className={`${TD} text-right`}>
                  {b.advances_held === '0' ? '' : money(b.advances_held)}
                </td>
                <td className={`${TD} whitespace-nowrap text-right`}>
                  {removing === b.buyer ? (
                    <Confirm
                      title={`Remove ${b.buyer}?`}
                      detail="They leave the list. Nothing was sold to them, so no account is lost."
                      confirmLabel="Remove"
                      danger
                      busy={busy}
                      onConfirm={() => void remove(b)}
                      onCancel={() => setRemoving(null)}
                    />
                  ) : (
                    <>
                      <Button variant="ghost" onPress={() => setViewing(b.buyer)}>
                        Statement<span className="sr-only"> for {b.buyer}</span>
                      </Button>
                      {b.id ? (
                        <Button
                          variant="ghost"
                          onPress={() => {
                            setDone('');
                            setFailure('');
                            setEditing(b);
                          }}
                        >
                          Edit<span className="sr-only"> {b.buyer}</span>
                        </Button>
                      ) : null}
                      {b.id && b.sales === 0 && b.advances_held === '0' ? (
                        <Button variant="ghost" onPress={() => setRemoving(b.buyer)}>
                          Remove<span className="sr-only"> {b.buyer}</span>
                        </Button>
                      ) : null}
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}

      {editing ? (
        <Modal
          label={editing === 'new' ? 'Add a buyer' : `Change ${editing.buyer}`}
          size="md"
          onClose={() => setEditing(null)}
        >
          <BuyerForm
            buyer={editing === 'new' ? undefined : editing}
            onClose={() => setEditing(null)}
            onSaved={(message) => {
              setEditing(null);
              setDone(message);
              setOnlyOwing(false);
              buyers.reload();
            }}
          />
        </Modal>
      ) : null}

      {viewing ? (
        <Modal label={`Statement for ${viewing}`} size="lg" onClose={() => setViewing(null)}>
          <ModalBody title={viewing}>
            <Statement buyer={viewing} />
          </ModalBody>
        </Modal>
      ) : null}
    </div>
  );
}
