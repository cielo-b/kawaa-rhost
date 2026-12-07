'use client';

import { SelectField, TextField } from '@/components/ui/fields';
import { Card } from '@/components/ui/layout';
import type { Form } from '@/lib/form';
import {
  GENDERS,
  MEMBERSHIP_STATUSES,
  PAYOUT_METHODS,
  type Facility,
  type FarmerGroup,
} from '@/lib/models';

/**
 * The fields a farmer has whether they are being registered or corrected.
 *
 * Registering and editing differ at the edges — only a new farmer is checked
 * for duplicates and can be given a first plot, only an existing one has a
 * status to change — but the person's own details are the same either way, so
 * they live here rather than in two forms that would drift apart.
 */
export type FarmerValues = {
  full_name: string;
  gender: string;
  year_of_birth: string;
  phone: string;
  national_id: string;
  home_facility_id: string;
  group_id: string;
  province: string;
  district: string;
  sector: string;
  cell: string;
  village: string;
  membership_status: string;
  membership_date: string;
  payout_method: string;
  payout_account: string;
};

/** The field names the API blames, mapped to the form's own. */
export const FARMER_SERVER_FIELDS: Record<string, keyof FarmerValues> = {
  full_name: 'full_name',
  gender: 'gender',
  year_of_birth: 'year_of_birth',
  phone: 'phone',
  national_id: 'national_id',
  home_facility_id: 'home_facility_id',
  group_id: 'group_id',
  province: 'province',
  district: 'district',
  sector: 'sector',
  cell: 'cell',
  village: 'village',
  membership_status: 'membership_status',
  membership_date: 'membership_date',
  payout_method: 'payout_method',
  payout_account: 'payout_account',
};

export function FarmerFields<T extends FarmerValues>({
  form,
  sites,
  groups,
  nationalIdHint,
}: {
  form: Form<T>;
  sites: Facility[];
  groups: FarmerGroup[];
  /** Differs between registering and editing, where the ID is masked. */
  nationalIdHint: string;
}) {
  const siteOptions = sites
    .filter((f) => f.type === 'collection_site' && f.status === 'active')
    .map((f) => ({ value: f.id, label: `${f.name} (${f.code})` }));

  const groupOptions = groups
    .filter((g) => g.status === 'active')
    .map((g) => ({ value: g.id, label: `${g.name} (${g.code})` }));

  return (
    <>
      <Card heading="Who they are">
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            field={form.field('full_name')}
            label="Full name"
            placeholder="Mukamana Jeanne"
          />
          <SelectField field={form.field('gender')} label="Gender" options={GENDERS} />
          <TextField
            field={form.field('year_of_birth')}
            label="Year of birth"
            inputMode="numeric"
            placeholder="1978"
          />
          <TextField
            field={form.field('phone')}
            label="Phone"
            type="tel"
            placeholder="0788123456"
            hint="Used for the delivery SMS. A local number is fine; the API normalizes it."
          />
          <TextField field={form.field('national_id')} label="National ID" hint={nationalIdHint} />
        </div>
      </Card>

      <Card heading="Where they deliver">
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            field={form.field('home_facility_id')}
            label="Home collection site"
            options={siteOptions}
            placeholder="Choose a site…"
            hint="The site they normally bring coffee to. They can still deliver elsewhere."
          />
          <SelectField
            field={form.field('group_id')}
            label="Farmer group"
            options={groupOptions}
            placeholder="No group"
            hint="A group of farmers who deliver together, if the cooperative uses them."
          />
        </div>
      </Card>

      <Card heading="Where they live">
        <p className="mb-4 text-sm text-muted">
          Rwanda&rsquo;s administrative units. The village matters most: it is what tells two
          farmers with similar names apart.
        </p>
        <div className="grid gap-4 sm:grid-cols-3">
          <TextField field={form.field('province')} label="Province" />
          <TextField field={form.field('district')} label="District" />
          <TextField field={form.field('sector')} label="Sector" />
          <TextField field={form.field('cell')} label="Cell" />
          <TextField field={form.field('village')} label="Village" />
        </div>
      </Card>

      <Card heading="Membership and payment">
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            field={form.field('membership_status')}
            label="Membership"
            options={MEMBERSHIP_STATUSES}
            hint="A non-member can still sell to the cooperative."
          />
          <TextField
            field={form.field('membership_date')}
            label="Member since"
            type="date"
            hint="When they joined, if they are a member."
          />
          <SelectField
            field={form.field('payout_method')}
            label="How they are paid"
            options={PAYOUT_METHODS}
          />
          <TextField
            field={form.field('payout_account')}
            label="Account or number"
            placeholder="0788123456"
            hint="The mobile money number or bank account. Not needed for cash."
          />
        </div>
      </Card>
    </>
  );
}
