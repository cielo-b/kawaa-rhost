'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { email, maxLength, required, useForm } from '@/lib/form';
import type { Branch } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';

type Values = {
  name: string;
  status: string;
  registration_number: string;
  district: string;
  sector: string;
  cell: string;
  contact_name: string;
  contact_phone: string;
  contact_email: string;
  notes: string;
};

const SERVER_FIELDS: Record<string, keyof Values> = {
  name: 'name',
  status: 'status',
  registration_number: 'registration_number',
  district: 'district',
  sector: 'sector',
  cell: 'cell',
  contact_name: 'contact_name',
  contact_phone: 'contact_phone',
  contact_email: 'contact_email',
  notes: 'notes',
};

const STATUSES = [
  { value: 'active', label: 'Active' },
  { value: 'inactive', label: 'Inactive' },
];

/**
 * Changing a branch: what it is called, where it is registered, who to call,
 * and whether it is still in use.
 *
 * The code is not here and the API will not change it: a branch groups sites
 * whose receipts and reports already carry it. A branch is deactivated rather
 * than deleted, because its sites, members and seasons all point at it.
 */
export function EditBranchModal({
  branch,
  onClose,
  onSaved,
}: {
  branch: Branch;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: {
      name: branch.name,
      status: branch.status,
      registration_number: branch.registration_number ?? '',
      district: branch.district ?? '',
      sector: branch.sector ?? '',
      cell: branch.cell ?? '',
      contact_name: branch.contact_name ?? '',
      contact_phone: branch.contact_phone ?? '',
      contact_email: branch.contact_email ?? '',
      notes: branch.notes ?? '',
    },
    rules: {
      name: [required('Give the branch a name.'), maxLength(200)],
      status: [required()],
      registration_number: [maxLength(64)],
      district: [maxLength(100)],
      sector: [maxLength(100)],
      cell: [maxLength(100)],
      contact_name: [maxLength(200)],
      contact_phone: [maxLength(32)],
      contact_email: [email(), maxLength(320)],
      notes: [maxLength(1000)],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        // Every field is sent, including the empty ones: the API reads "" as
        // clearing a value, which is how a contact is removed.
        await api.patch<Branch>(`/branches/${branch.id}`, {
          name: v.name.trim(),
          status: v.status,
          registration_number: v.registration_number.trim(),
          district: v.district.trim(),
          sector: v.sector.trim(),
          cell: v.cell.trim(),
          contact_name: v.contact_name.trim(),
          contact_phone: v.contact_phone.trim(),
          contact_email: v.contact_email.trim(),
          notes: v.notes.trim(),
        });
        onSaved();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: SERVER_FIELDS[fe.field] ?? ('name' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const title = `Edit branch ${branch.name}`;

  return (
    <Modal label={title} onClose={onClose} error={failure}>
      <ModalBody title={title}>
        <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
          <div>
            <div className="grid gap-4 sm:grid-cols-2">
              <TextField field={form.field('name')} label="Name" />
              <SelectField
                field={form.field('status')}
                label="Status"
                options={STATUSES}
                hint="Inactive keeps its sites and history and stops the branch being used again."
              />
              <TextField
                field={form.field('registration_number')}
                label="Registration number"
                hint="As it appears on the cooperative's paperwork."
              />
            </div>
            <p className="mt-4 text-sm text-muted">
              The code ({branch.code}) cannot be changed: reports and the sites under this branch
              already carry it.
            </p>
          </div>

          <fieldset>
            <legend className="mb-2 text-sm font-bold text-ink">Where it is</legend>
            <div className="grid gap-4 sm:grid-cols-3">
              <TextField field={form.field('district')} label="District" />
              <TextField field={form.field('sector')} label="Sector" />
              <TextField field={form.field('cell')} label="Cell" />
            </div>
          </fieldset>

          <fieldset>
            <legend className="mb-2 text-sm font-bold text-ink">Who to call</legend>
            <div className="grid gap-4 sm:grid-cols-3">
              <TextField field={form.field('contact_name')} label="Name" />
              <TextField
                field={form.field('contact_phone')}
                label="Phone"
                type="tel"
                placeholder="+250788123456"
              />
              <TextField field={form.field('contact_email')} label="Email" type="email" />
            </div>
          </fieldset>

          <div>
            <TextField field={form.field('notes')} label="Notes" />
          </div>

          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Save changes
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      </ModalBody>
    </Modal>
  );
}
