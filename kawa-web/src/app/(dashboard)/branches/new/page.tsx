'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { email, required, useForm } from '@/lib/form';
import type { Branch } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';

export default function BranchNewPage() {
  return (
    <Guard permissions={['facility.manage']}>
      <BranchNew />
    </Guard>
  );
}

const INITIAL = {
  code: '',
  name: '',
  registration_number: '',
  district: '',
  sector: '',
  cell: '',
  contact_name: '',
  contact_phone: '',
  contact_email: '',
};

type Values = typeof INITIAL;

/** This form's names match the API's, so a server error maps straight across. */
const SERVER_FIELDS = new Set<string>(Object.keys(INITIAL));

/**
 * Adds a branch: a place that receives coffee, together with the sites that
 * feed it. Its facilities are attached afterwards, when each site, station or
 * warehouse is created or edited.
 */
function BranchNew() {
  const router = useRouter();
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      name: [required('Give the branch a name.')],
      code: [required('Give the branch a short code.')],
      contact_email: [email('That does not look like an email address.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      const text = (s: string) => s.trim() || undefined;
      try {
        await api.post<Branch>('/branches', {
          code: v.code.trim(),
          name: v.name.trim(),
          registration_number: text(v.registration_number),
          district: text(v.district),
          sector: text(v.sector),
          cell: text(v.cell),
          contact_name: text(v.contact_name),
          contact_phone: text(v.contact_phone),
          contact_email: text(v.contact_email),
        });
        router.push('/branches');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS.has(fe.field));
          if (unmapped.length) {
            setFailure(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          return e.fields
            .filter((fe) => SERVER_FIELDS.has(fe.field))
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: fe.field as keyof Values,
            }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <>
      <PageHeader
        title="Add branch"
        subtitle="Mushubati or Kabutare, for example: the branch that receives cherry from its sites, washes it and dries it."
      />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="Branch">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" placeholder="Mushubati" />
            <TextField
              field={form.field('code')}
              label="Short code"
              placeholder="MUSHUBATI"
              hint="Letters, digits and dashes. It cannot be changed later."
            />
            <TextField
              field={form.field('registration_number')}
              label="Registration number"
              hint="With the cooperatives agency or NAEB, if it has one."
            />
          </div>
        </Card>

        <Card heading="Location">
          <div className="grid gap-4 sm:grid-cols-3">
            <TextField field={form.field('district')} label="District" placeholder="Karongi" />
            <TextField field={form.field('sector')} label="Sector" placeholder="Rubengera" />
            <TextField field={form.field('cell')} label="Cell" placeholder="Rubengera" />
          </div>
        </Card>

        <Card heading="Contact">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              field={form.field('contact_name')}
              label="Branch manager"
              placeholder="Jean Bosco"
            />
            <TextField
              field={form.field('contact_phone')}
              label="Phone number"
              type="tel"
              placeholder="0788123456"
            />
            <TextField field={form.field('contact_email')} label="Email" type="email" />
          </div>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Add branch
          </Button>
          <LinkButton href="/branches" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
