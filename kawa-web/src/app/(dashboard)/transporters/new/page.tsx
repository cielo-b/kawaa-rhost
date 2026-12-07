'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { SitePicker } from '@/components/ui/site-picker';
import { api } from '@/lib/api';
import { minLength, required, useForm } from '@/lib/form';
import { PAYOUT_METHODS, VEHICLE_TYPES, type Facility, type Transporter } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

export default function TransporterNewPage() {
  return (
    <Guard permissions={['transporter.manage']}>
      <TransporterNew />
    </Guard>
  );
}

const KINDS = [
  { value: 'individual', label: 'A person' },
  { value: 'company', label: 'A company' },
];

const INITIAL = {
  name: '',
  kind: 'individual',
  phone: '',
  contact_person: '',
  vehicle_type: 'motorcycle',
  plate_number: '',
  payout_method: 'cash',
  payout_account: '',
  password: '',
};

type Values = typeof INITIAL;

const SERVER_FIELDS: Record<string, keyof Values> = {
  name: 'name',
  kind: 'kind',
  phone: 'phone',
  contact_person: 'contact_person',
  vehicle_type: 'vehicle_type',
  plate_number: 'plate_number',
  payout_method: 'payout_method',
  payout_account: 'payout_account',
  'login.password': 'password',
};

/**
 * Registers a transporter. A login is optional: many transporters have no
 * smartphone, and then an agent records their pickups for them.
 */
function TransporterNew() {
  const router = useRouter();

  const [failure, setFailure] = useState('');
  const [sitesProblem, setSitesProblem] = useState('');
  const [sites, setSites] = useState<string[]>([]);

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const activeSites = facilities.value.filter((f) => f.status === 'active');

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      name: [required("Enter the transporter's name.")],
      vehicle_type: [required()],
      password: [minLength(8, 'Use at least 8 characters, or leave it empty.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      setSitesProblem('');
      if (sites.length === 0) {
        setSitesProblem('Choose at least one site.');
        return;
      }
      if (v.password && !v.phone.trim()) {
        return {
          kind: 'required',
          message: 'A login needs a phone number to sign in with.',
          field: 'phone' as const,
        };
      }
      try {
        await api.post<Transporter>('/transporters', {
          name: v.name.trim(),
          kind: v.kind,
          vehicle_type: v.vehicle_type,
          facility_ids: sites,
          payout_method: v.payout_method,
          ...(v.phone.trim() ? { phone: v.phone.trim() } : {}),
          ...(v.contact_person.trim() ? { contact_person: v.contact_person.trim() } : {}),
          ...(v.plate_number.trim() ? { plate_number: v.plate_number.trim() } : {}),
          ...(v.payout_account.trim() ? { payout_account: v.payout_account.trim() } : {}),
          ...(v.password ? { login: { password: v.password } } : {}),
        });
        router.push('/transporters');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS[fe.field]);
          if (unmapped.length) {
            setSitesProblem(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          return e.fields
            .filter((fe) => SERVER_FIELDS[fe.field])
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: SERVER_FIELDS[fe.field]!,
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
        title="Add transporter"
        subtitle="Someone who carries coffee from the farms to a site, or loads on to a station."
      />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="Transporter">
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField field={form.field('name')} label="Name" placeholder="Jean Bosco" />
            <SelectField field={form.field('kind')} label="Individual or company" options={KINDS} />
            <TextField
              field={form.field('phone')}
              label="Phone number"
              type="tel"
              placeholder="0788123456"
            />
            <TextField
              field={form.field('contact_person')}
              label="Contact person"
              hint="For a company: who to call."
            />
            <SelectField
              field={form.field('vehicle_type')}
              label="How they carry it"
              options={VEHICLE_TYPES}
            />
            <TextField
              field={form.field('plate_number')}
              label="Plate number"
              placeholder="RAD 123 A"
            />
          </div>
        </Card>

        <Card heading="Sites">
          {facilities.isLoading ? (
            <Loading label="Loading sites…" />
          ) : (
            <SitePicker
              sites={activeSites}
              selected={sites}
              onChange={setSites}
              label="Where they deliver"
              hint="A transporter can only be used at the sites they are assigned to. At least one is needed."
              problem={sitesProblem}
            />
          )}
        </Card>

        <Card heading="Payout">
          <div className="grid gap-4 sm:grid-cols-2">
            <SelectField
              field={form.field('payout_method')}
              label="How they are paid"
              options={PAYOUT_METHODS}
            />
            <TextField
              field={form.field('payout_account')}
              label="Payout account"
              hint="Mobile money number or bank account."
            />
          </div>
        </Card>

        <Card heading="Own login (optional)">
          <p className="mb-4 text-sm text-muted">
            Set a password only if this transporter has a smartphone and will record their own
            pickups. It needs their phone number above. Otherwise leave it empty and an agent
            records pickups for them.
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              field={form.field('password')}
              label="Temporary password"
              type="password"
              hint="At least 8 characters."
            />
          </div>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Add transporter
          </Button>
          <LinkButton href="/transporters" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
