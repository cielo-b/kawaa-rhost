'use client';

import { useState, type ReactNode } from 'react';

import { Button } from '@/components/ui/button';
import { Loading } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { weighedLines, type Weighed } from '@/lib/dry-mill';
import { NO_CLIENT, clientFields, clientProblem } from '@/lib/milling-client';
import type { DryMillScreen, Grade, MillingClient, MillingLot } from '@/lib/models';
import { kilos, money } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

import { ClientPicker } from './client-picker';
import { WeighList } from './weigh-list';

const INPUT = 'w-full rounded-field border border-line bg-white px-3 py-2 text-sm';
const AMOUNT = /^\d+(\.\d{1,2})?$/;
/** Where the cooperative keeps no categories of dried parchment, it is weighed as one. */
const NO_CATEGORY = 'none';

/** A dialog with one saving action; `check` says what is wrong before anything is sent. */
function Action({
  title,
  save,
  check,
  send,
  onClose,
  onSaved,
  children,
}: {
  title: string;
  save: string;
  check: () => string;
  send: () => Promise<unknown>;
  onClose: () => void;
  onSaved: () => void;
  children: ReactNode;
}) {
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    const problem = check();
    setFailure(problem);
    if (problem) return;
    setBusy(true);
    try {
      await send();
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal label={title} onClose={onClose} error={failure}>
      <ModalBody title={title}>
        <div className="flex flex-col gap-4">
          {children}
          <div className="flex gap-2">
            <Button busy={busy} onPress={() => void submit()}>
              {save}
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}

function Text({
  label,
  value,
  onChange,
  numeric = false,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  numeric?: boolean;
}) {
  return (
    <label className="text-sm text-ink">
      {label}
      <input
        inputMode={numeric ? 'decimal' : undefined}
        className={INPUT}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  );
}

export function ReceiveLot({
  facilityId,
  onClose,
  onSaved,
}: {
  facilityId: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [id] = useState(() => crypto.randomUUID());
  const [entry, setEntry] = useState(NO_CLIENT);
  const [note, setNote] = useState('');
  const [weighed, setWeighed] = useState<Weighed>({});
  const clients = useResource<MillingClient[]>(
    () => api.items<MillingClient>('/dry-mill/clients'),
    [],
    [],
  );
  const grades = useResource<Grade[]>(() => api.items<Grade>('/grades'), [], []);
  const categories = grades.value.filter(
    (g) => g.coffee_form === 'dry_parchment' && g.status === 'active' && !g.is_screen,
  );
  const items =
    categories.length > 0
      ? categories.map((g) => ({ key: g.id, name: g.name }))
      : [{ key: NO_CATEGORY, name: 'Parchment' }];
  const got = weighedLines(
    items.map((i) => i.key),
    weighed,
  );
  return (
    <Action
      title="Receive a client’s coffee"
      save="Receive"
      onClose={onClose}
      onSaved={onSaved}
      check={() => (entry.isNew ? '' : clientProblem(entry, clients.value)) || got.problem}
      send={() =>
        api.post('/dry-mill/lots', {
          id,
          facility_id: facilityId,
          ...clientFields(entry),
          lines: got.lines.map((l) => ({
            grade_id: l.key === NO_CATEGORY ? null : l.key,
            kg: l.kg,
            sacks: l.sacks,
          })),
          ...(note.trim() ? { note: note.trim() } : {}),
        })
      }
    >
      {clients.isLoading ? (
        <Loading />
      ) : (
        <ClientPicker clients={clients.value} value={entry} onChange={setEntry} />
      )}
      {grades.isLoading ? (
        <Loading />
      ) : (
        <WeighList
          title="Parchment weighed, by category"
          items={items}
          value={weighed}
          onChange={setWeighed}
        />
      )}
      <p className="text-sm font-semibold text-ink" role="status">
        Total {kilos(String(got.totalKg))}
      </p>
      <Text label="Note (optional)" value={note} onChange={setNote} />
      <p className="text-sm text-muted">
        The fee in force now applies to this lot. It cannot be changed once saved.
      </p>
    </Action>
  );
}

export function ScreenLot({
  lot,
  onClose,
  onSaved,
}: {
  lot: MillingLot;
  onClose: () => void;
  onSaved: () => void;
}) {
  const screens = useResource<DryMillScreen[]>(
    () => api.items<DryMillScreen>('/dry-mill/screens'),
    [],
    [],
  );
  const active = screens.value.filter((s) => s.status === 'active');
  const [weighed, setWeighed] = useState<Weighed>({});
  const out = weighedLines(
    active.map((s) => s.id),
    weighed,
  );
  return (
    <Action
      title={`Weigh ${lot.number} into screens`}
      save="Save the weighing"
      onClose={onClose}
      onSaved={onSaved}
      check={() =>
        out.problem ||
        (out.totalKg > Number(lot.received_kg)
          ? 'What came out cannot weigh more than what was received.'
          : '')
      }
      send={() =>
        api.post(`/dry-mill/lots/${lot.id}/screening`, {
          lines: out.lines.map((l) => ({ screen_id: l.key, kg: l.kg, sacks: l.sacks })),
        })
      }
    >
      <p className="text-sm text-muted">
        {lot.client_name}: {kilos(lot.received_kg)} received (
        {lot.lines.map((l) => `${l.grade_name ?? 'Parchment'} ${kilos(l.kg)}`).join(', ')}). Fee{' '}
        {money(lot.amount, lot.currency)}.
      </p>
      {screens.isLoading ? <Loading /> : null}
      {!screens.isLoading && active.length === 0 ? (
        <p className="text-sm text-warn">Register a screen first, under the Screens tab.</p>
      ) : null}
      {active.length > 0 ? (
        <WeighList
          title="Green coffee weighed, by screen"
          items={active.map((s) => ({ key: s.id, name: s.name }))}
          value={weighed}
          onChange={setWeighed}
        />
      ) : null}
      <p className="text-sm font-semibold text-ink" role="status">
        {kilos(String(out.totalKg))} out of {kilos(lot.received_kg)}
      </p>
    </Action>
  );
}

export function PayLot({
  lot,
  onClose,
  onSaved,
}: {
  lot: MillingLot;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [id] = useState(() => crypto.randomUUID());
  const [amount, setAmount] = useState('');
  const [method, setMethod] = useState('cash');
  const [reference, setReference] = useState('');
  return (
    <Action
      title={`Payment for ${lot.number}`}
      save="Record payment"
      onClose={onClose}
      onSaved={onSaved}
      check={() =>
        !AMOUNT.test(amount.trim()) || Number(amount) <= 0
          ? 'Give the amount received.'
          : Number(amount) > Number(lot.balance)
            ? 'That is more than is owed.'
            : ''
      }
      send={() =>
        api.post(`/dry-mill/lots/${lot.id}/payments`, {
          id,
          amount: amount.trim(),
          method,
          ...(reference.trim() ? { reference: reference.trim() } : {}),
        })
      }
    >
      <p className="text-sm text-muted">
        {lot.client_name} owes {money(lot.balance, lot.currency)}.
      </p>
      <Text label="Amount received" numeric value={amount} onChange={setAmount} />
      <label className="text-sm text-ink">
        How
        <Select
          aria-label="How it was paid"
          className={INPUT}
          value={method}
          onChange={setMethod}
          options={[
            { value: 'cash', label: 'Cash' },
            { value: 'mobile_money', label: 'Mobile money' },
            { value: 'bank_transfer', label: 'Bank transfer' },
            { value: 'cheque', label: 'Cheque' },
          ]}
        />
      </label>
      <Text label="Reference (optional)" value={reference} onChange={setReference} />
      <p className="text-sm text-muted">A payment cannot be changed once saved.</p>
    </Action>
  );
}

export function ReleaseLot({
  lot,
  onClose,
  onSaved,
}: {
  lot: MillingLot;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [collector, setCollector] = useState('');
  const owed = Number(lot.balance) > 0;
  return (
    <Action
      title={`Release ${lot.number}`}
      save={owed ? 'Release on credit' : 'Release'}
      onClose={onClose}
      onSaved={onSaved}
      check={() => (collector.trim() ? '' : 'Name who collects it.')}
      send={() =>
        api.post(`/dry-mill/lots/${lot.id}/release`, {
          collected_by: collector.trim(),
          on_credit: owed,
        })
      }
    >
      <p className={`text-sm ${owed ? 'text-warn' : 'text-muted'}`}>
        {owed
          ? `${money(lot.balance, lot.currency)} is still owed. The coffee will leave on credit.`
          : 'Paid in full.'}
      </p>
      <Text label="Collected by" value={collector} onChange={setCollector} />
    </Action>
  );
}
