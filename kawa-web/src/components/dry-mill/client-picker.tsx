'use client';

import { useId, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Select } from '@/components/ui/select';
import { NO_CLIENT, clientProblem, storedClient, type ClientEntry } from '@/lib/milling-client';
import type { MillingClient } from '@/lib/models';

const INPUT = 'w-full rounded-field border border-line bg-white px-3 py-2 text-sm';

/** Picks a stored client by searching. A new one is entered in a dialog behind New client. */
export function ClientPicker({
  clients,
  value,
  onChange,
}: {
  clients: MillingClient[];
  value: ClientEntry;
  onChange: (entry: ClientEntry) => void;
}) {
  const id = useId();
  const [adding, setAdding] = useState(false);
  const chosen = value.isNew ? undefined : storedClient(clients, value.name);
  const options = clients.map((c) => ({
    value: c.name,
    label: c.name,
    hint: [c.contact, c.work_address].filter(Boolean).join(' · '),
  }));
  if (value.isNew) options.unshift({ value: value.name, label: value.name, hint: 'New client' });

  return (
    <>
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-48 flex-1 text-sm text-ink">
          <label htmlFor={id}>Client</label>
          <Select
            id={id}
            search
            className={INPUT}
            value={value.name}
            placeholder="Search stored clients"
            options={options}
            onChange={(name) => {
              if (value.isNew && name === value.name) return;
              const next = storedClient(clients, name);
              onChange({ ...NO_CLIENT, name, address: next?.work_address ?? '' });
            }}
          />
        </div>
        <Button variant="ghost" onPress={() => setAdding(true)}>
          New client
        </Button>
      </div>
      {value.isNew ? (
        <p className="text-sm text-muted" role="status">
          New client{[value.contact, value.address].filter(Boolean).map((d) => ` · ${d}`)}. Saved
          when you press Receive.
        </p>
      ) : null}
      {chosen ? (
        <>
          {chosen.contact ? <p className="text-sm text-muted">Contact: {chosen.contact}</p> : null}
          <Field
            label="Work address (optional)"
            value={value.address}
            maxLength={200}
            onChange={(address) => onChange({ ...value, address })}
          />
        </>
      ) : null}
      {adding ? (
        <NewClient
          clients={clients}
          initial={value.isNew ? value : { ...NO_CLIENT, isNew: true }}
          onClose={() => setAdding(false)}
          onAdd={(entry) => {
            onChange(entry);
            setAdding(false);
          }}
        />
      ) : null}
    </>
  );
}

function NewClient({
  clients,
  initial,
  onClose,
  onAdd,
}: {
  clients: MillingClient[];
  initial: ClientEntry;
  onClose: () => void;
  onAdd: (entry: ClientEntry) => void;
}) {
  const [entry, setEntry] = useState(initial);
  const [failure, setFailure] = useState('');
  const set = (patch: Partial<ClientEntry>) => setEntry((x) => ({ ...x, ...patch }));
  const add = () => {
    const problem = clientProblem(entry, clients);
    setFailure(problem);
    if (!problem) onAdd({ ...entry, name: entry.name.trim() });
  };

  return (
    <Modal label="New client" size="md" error={failure} onClose={onClose}>
      <ModalBody title="New client">
        <div className="flex flex-col gap-4">
          <Field
            label="Name"
            value={entry.name}
            maxLength={200}
            onChange={(name) => set({ name })}
          />
          <Field
            label="Phone or email (optional)"
            value={entry.contact}
            maxLength={100}
            onChange={(contact) => set({ contact })}
          />
          <Field
            label="Work address (optional)"
            value={entry.address}
            maxLength={200}
            onChange={(address) => set({ address })}
          />
          <div className="flex gap-2">
            <Button onPress={add}>Add client</Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}

function Field({
  label,
  value,
  maxLength,
  onChange,
}: {
  label: string;
  value: string;
  maxLength: number;
  onChange: (v: string) => void;
}) {
  return (
    <label className="text-sm text-ink">
      {label}
      <input
        className={INPUT}
        value={value}
        maxLength={maxLength}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  );
}
