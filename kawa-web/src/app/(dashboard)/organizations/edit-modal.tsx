'use client';

import { DryMillOption } from '@/components/dry-mill-option';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { email, required, useForm } from '@/lib/form';
import {
  ORGANIZATION_LEVELS,
  ORGANIZATION_TYPES,
  ORGANIZATION_TYPE_CHOICES,
  type Organization,
  labelFor,
} from '@/lib/models';
import { useSession } from '@/lib/session';
import { ApiError, errorMessage } from '@/lib/problem';

/** Corrects an organization's details. Its code and type are fixed once registered. */
export function EditModal({
  organization,
  onClose,
  onSaved,
}: {
  organization: Organization;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [failure, setFailure] = useState('');
  const o = organization;
  const { isPlatformAdmin } = useSession();
  const [hasDryMill, setHasDryMill] = useState(o.has_dry_mill);
  // An older record may have a type that is no longer offered; keep it so the field can show it.
  const types = ORGANIZATION_TYPE_CHOICES.some((t) => t.value === o.type)
    ? ORGANIZATION_TYPE_CHOICES
    : [
        ...ORGANIZATION_TYPE_CHOICES,
        { value: o.type, label: labelFor(ORGANIZATION_TYPES, o.type) },
      ];

  const form = useForm({
    initial: {
      type: o.type,
      name: o.name,
      level: o.level,
      district: o.district ?? '',
      sector: o.sector ?? '',
      cell: o.cell ?? '',
      contact_name: o.contact_name ?? '',
      contact_phone: o.contact_phone ?? '',
      contact_email: o.contact_email ?? '',
      default_currency: o.default_currency,
      timezone: o.timezone,
    },
    rules: {
      type: [required()],
      name: [required('Give the organization a name.')],
      level: [required()],
      contact_email: [email('That does not look like an email address.')],
      default_currency: [required('Enter a three-letter currency.')],
      timezone: [required('Enter a time zone.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.put<Organization>(`/organizations/${o.id}/details`, {
          ...v,
          name: v.name.trim(),
          ...(hasDryMill !== o.has_dry_mill ? { has_dry_mill: hasDryMill } : {}),
        });
        onSaved();
        onClose();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const known = e.fields.filter((fe) => fe.field in v);
          if (known.length < e.fields.length) setFailure(errorMessage(e));
          return known.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: fe.field as keyof typeof v,
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Modal label={`Edit ${o.name}`} onClose={onClose} error={failure}>
      <ModalBody title={`Edit ${o.name}`}>
        <form onSubmit={form.submit} noValidate className="flex flex-col gap-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" />
            <SelectField field={form.field('type')} label="Type" options={types} />
            <SelectField field={form.field('level')} label="Level" options={ORGANIZATION_LEVELS} />
            <TextField field={form.field('district')} label="District" />
            <TextField field={form.field('sector')} label="Sector" />
            <TextField field={form.field('cell')} label="Cell" />
            <TextField field={form.field('contact_name')} label="Contact person" />
            <TextField
              field={form.field('contact_phone')}
              label="Contact phone"
              type="tel"
              inputMode="tel"
            />
            <TextField field={form.field('contact_email')} label="Contact email" type="email" />
            <TextField
              field={form.field('default_currency')}
              label="Currency"
              hint="Three letters."
            />
            <TextField field={form.field('timezone')} label="Time zone" />
          </div>
          {isPlatformAdmin && form.values.type === 'cooperative' ? (
            <DryMillOption checked={hasDryMill} onChange={setHasDryMill} />
          ) : null}
          {form.values.type !== o.type ? (
            <Banner kind="warn">
              Changing the type clears the access that depended on it: a regulator loses the
              cooperatives it was given, and a cooperative is no longer visible to regulators.
            </Banner>
          ) : null}
          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Save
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
