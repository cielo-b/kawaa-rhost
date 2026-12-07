'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { FarmerFields, FARMER_SERVER_FIELDS, type FarmerValues } from '@/components/farmer-fields';
import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import {
  FARMER_STATUSES,
  type Facility,
  type Farmer,
  type FarmerDetail,
  type FarmerGroup,
} from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { Plots } from './plots';

export default function FarmerEditPage() {
  return (
    <Guard permissions={['farmer.update']}>
      <FarmerEdit />
    </Guard>
  );
}

type Values = FarmerValues & { status: string };

/**
 * The statuses a registrar may set. `merged` is left out because it is not a
 * decision — the API sets it when two records are merged — and the update
 * endpoint refuses it.
 */
const SETTABLE_STATUSES = FARMER_STATUSES.filter((s) => s.value !== 'merged');

/** Waits for the farmer so the form opens on what is saved. */
function FarmerEdit() {
  const id = useQueryParam('id');

  // The detail endpoint answers with the farmer *and* their plots and
  // consents. Typing it as Farmer is what hid the plots.
  const farmer = useResource<FarmerDetail | null>(
    () => (id ? api.get<FarmerDetail>(`/farmers/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );
  const sites = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const groups = useResource<FarmerGroup[]>(() => api.items<FarmerGroup>('/farmer-groups'), [], []);

  if (!id) {
    return (
      <>
        <PageHeader title="Edit farmer" />
        <Banner kind="warn">No farmer was chosen.</Banner>
        <div className="mt-4">
          <LinkButton href="/farmers" variant="ghost">
            Back to farmers
          </LinkButton>
        </div>
      </>
    );
  }

  if (farmer.isLoading || sites.isLoading || groups.isLoading) {
    return <Loading label="Loading farmer…" />;
  }
  if (farmer.error) return <Banner kind="danger">{errorMessage(farmer.error)}</Banner>;
  if (!farmer.value) return <Banner kind="warn">This farmer was not found.</Banner>;

  return (
    <FarmerForm
      farmer={farmer.value}
      sites={sites.value}
      groups={groups.value}
      onPlotsChanged={farmer.reload}
    />
  );
}

/**
 * Correcting a farmer's record.
 *
 * The farmer number is not here and cannot change: it is on every receipt they
 * have been given. Neither is merging, which is its own decision with its own
 * endpoint — this is for a misspelled name, a new phone, a move to another
 * village.
 *
 * A farmer is never deleted. `exited` is how someone who has left the
 * cooperative stops being active while their deliveries and payments stay
 * readable.
 */
function FarmerForm({
  farmer,
  sites,
  groups,
  onPlotsChanged,
}: {
  farmer: FarmerDetail;
  sites: Facility[];
  groups: FarmerGroup[];
  onPlotsChanged: () => void;
}) {
  const router = useRouter();
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: {
      full_name: farmer.full_name,
      gender: farmer.gender,
      year_of_birth: farmer.year_of_birth === null ? '' : String(farmer.year_of_birth),
      phone: farmer.phone ?? '',
      // The stored ID is encrypted and comes back masked, so this starts empty:
      // typing one replaces it, leaving it empty keeps what is stored.
      national_id: '',
      home_facility_id: farmer.home_facility_id,
      group_id: farmer.group_id ?? '',
      province: farmer.province ?? '',
      district: farmer.district ?? '',
      sector: farmer.sector ?? '',
      cell: farmer.cell ?? '',
      village: farmer.village ?? '',
      membership_status: farmer.membership_status,
      membership_date: farmer.membership_date ?? '',
      payout_method: farmer.payout_method,
      payout_account: farmer.payout_account ?? '',
      status: farmer.status,
    },
    rules: {
      full_name: [required('What is the farmer called?'), maxLength(200)],
      home_facility_id: [required('Which site do they deliver to?')],
      year_of_birth: [pattern(/^(19|20)\d{2}$/, 'A year, like 1978.')],
      phone: [maxLength(32)],
      national_id: [maxLength(40)],
      payout_account: [maxLength(64)],
      status: [required()],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.patch<Farmer>(`/farmers/${farmer.id}`, {
          full_name: v.full_name.trim(),
          gender: v.gender,
          ...(v.year_of_birth.trim() ? { year_of_birth: Number(v.year_of_birth) } : {}),
          phone: v.phone.trim(),
          // Only sent when something was typed: the API reads "" as clearing
          // the stored ID, and the field starts empty because it is masked.
          ...(v.national_id.trim() ? { national_id: v.national_id.trim() } : {}),
          home_facility_id: v.home_facility_id,
          // The API needs telling explicitly that a group was removed, since
          // an omitted group_id means "leave it alone".
          ...(v.group_id ? { group_id: v.group_id } : { clear_group: true }),
          province: v.province.trim(),
          district: v.district.trim(),
          sector: v.sector.trim(),
          cell: v.cell.trim(),
          village: v.village.trim(),
          membership_status: v.membership_status,
          ...(v.membership_date.trim() ? { membership_date: v.membership_date } : {}),
          payout_method: v.payout_method,
          payout_account: v.payout_account.trim(),
          status: v.status,
        });
        router.push('/farmers');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: FARMER_SERVER_FIELDS[fe.field] ?? ('full_name' as const),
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
        title={farmer.full_name}
        subtitle={`${farmer.farmer_number}${
          farmer.national_id_masked ? ` · ID ${farmer.national_id_masked}` : ''
        }`}
      />

      {farmer.status === 'merged' ? (
        <div className="mb-5 max-w-2xl">
          <Banner kind="warn">
            This record was merged into another farmer, so it is kept for history only. Edit the
            record it was merged into instead.
          </Banner>
        </div>
      ) : null}

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <FarmerFields
          form={form}
          sites={sites}
          groups={groups}
          nationalIdHint={
            farmer.national_id_masked
              ? `Stored encrypted; ${farmer.national_id_masked} is all that can be shown. Leave empty to keep it, or type a new one to replace it.`
              : 'None recorded. Stored encrypted and never shown again in full.'
          }
        />

        <Card heading="Status">
          <div className="max-w-md">
            <SelectField
              field={form.field('status')}
              label="Registration status"
              options={SETTABLE_STATUSES}
              hint="A farmer is never deleted. Exited is how someone who has left stops being active while their deliveries and payments stay readable."
            />
          </div>
          <p className="mt-4 text-sm text-muted">
            The farmer number ({farmer.farmer_number}) cannot be changed: it is on every receipt
            they have been given.
          </p>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting} disabled={farmer.status === 'merged'}>
            Save changes
          </Button>
          <LinkButton href="/farmers" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>

      {/*
        Outside the form on purpose: a plot is its own record at the API, so it
        saves on its own and saving the farmer's name never waits on it.
      */}
      <div className="mt-5 max-w-2xl">
        <Plots farmerId={farmer.id} farms={farmer.farms} onChanged={onPlotsChanged} />
      </div>
    </>
  );
}
