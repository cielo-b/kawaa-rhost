'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { SitePicker } from '@/components/ui/site-picker';
import { api } from '@/lib/api';
import { toRfc3339 } from '@/lib/datetime';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import {
  COFFEE_FORMS,
  RATE_MODELS,
  RATE_PAYERS,
  TRANSPORT_LEGS,
  VEHICLE_TYPES,
  type BoardSite,
  type CoffeeForm,
  type Facility,
  type RateModel,
  type RatePayer,
  type TransportLeg,
  type TransportRate,
} from '@/lib/models';
import { AMOUNT_PATTERN } from '@/lib/money';
import { errorMessage } from '@/lib/problem';

type Values = {
  leg: TransportLeg;
  destination_facility_id: string;
  coffee_form: CoffeeForm;
  model: RateModel;
  rate: string;
  minimum_per_trip: string;
  payer: RatePayer;
  farmer_share_percent: string;
  zone: string;
  vehicle_type: string;
  effective_from: string;
  notes: string;
};

/**
 * Setting a transport rate for one or more sites.
 *
 * The same rate usually applies across a cooperative's sites, so the sites are
 * a checklist and one submit proposes the rate for each of them — the API takes
 * a batch and saves it whole or not at all. Everything else on the form
 * describes the rate itself, and the fields that only matter sometimes appear
 * only then: a minimum per trip for the per-kilo-with-floor model, a share for
 * a split, a destination for the leg to a washing station.
 *
 * Like a coffee price, this is a proposal: it waits for a second person unless
 * the organization has that turned off, in which case a proposer who holds
 * pricing.approve saves it in force. The message after saving says which
 * happened rather than guessing.
 */
export function ProposeRate({
  seasonId,
  sites,
  stations,
  currency,
  onProposed,
}: {
  seasonId: string;
  /** The season's sites — always collection sites — which a rate is set for. */
  sites: BoardSite[];
  /**
   * The organization's washing stations, which are where a load can be sent.
   * Not the season's sites: those are the collection sites it is sent *from*,
   * and the API refuses anything that is not a washing station as a
   * destination.
   */
  stations: Facility[];
  currency: string;
  onProposed: () => void;
}) {
  const [siteIds, setSiteIds] = useState<string[]>([]);
  const [failure, setFailure] = useState('');
  const [saved, setSaved] = useState('');

  /** The season's sites, as the picker reads them. */
  const pickable = sites.map((s) => ({
    id: s.facility_id,
    code: s.facility_code,
    name: s.facility_name,
  }));

  const form = useForm<Values>({
    initial: {
      leg: 'farm_to_site',
      destination_facility_id: '',
      coffee_form: 'cherry',
      model: 'per_kg',
      rate: '',
      minimum_per_trip: '',
      payer: 'cooperative',
      farmer_share_percent: '',
      zone: '',
      vehicle_type: '',
      effective_from: '',
      notes: '',
    },
    rules: {
      rate: [
        required('What is the rate?'),
        pattern(AMOUNT_PATTERN, 'Digits and at most two decimals, like 15 or 15.50.'),
      ],
      minimum_per_trip: [pattern(AMOUNT_PATTERN, 'Digits and at most two decimals.')],
      farmer_share_percent: [pattern(/^\d{1,2}(\.\d{1,2})?$/, 'A percentage between 1 and 99.')],
      zone: [maxLength(100)],
      notes: [maxLength(500)],
    },
    onSubmit: async (v) => {
      setFailure('');
      setSaved('');
      if (siteIds.length === 0) {
        setFailure('Choose at least one site for this rate.');
        return;
      }
      // The API enforces each of these; saying them here points at the field.
      if (v.model === 'per_kg_with_min' && v.minimum_per_trip.trim() === '') {
        return {
          kind: 'required',
          message: 'This model needs a minimum per trip.',
          field: 'minimum_per_trip' as const,
        };
      }
      if (v.payer === 'split') {
        const share = Number(v.farmer_share_percent);
        if (!v.farmer_share_percent.trim() || !(share > 0 && share < 100)) {
          return {
            kind: 'required',
            message: 'A split needs the farmer’s share, between 1 and 99.',
            field: 'farmer_share_percent' as const,
          };
        }
      }
      if (v.leg === 'site_to_station') {
        if (!v.destination_facility_id) {
          return {
            kind: 'required',
            message: 'Which washing station does this load go to?',
            field: 'destination_facility_id' as const,
          };
        }
        if (v.payer !== 'cooperative') {
          return {
            kind: 'invalid',
            message: 'The cooperative pays to move its own coffee on to a station.',
            field: 'payer' as const,
          };
        }
        if (v.zone.trim() !== '') {
          return {
            kind: 'invalid',
            message: 'A zone describes where a farmer is, so it does not apply to this leg.',
            field: 'zone' as const,
          };
        }
      }
      let effectiveFrom: string | undefined;
      if (v.effective_from.trim() !== '') {
        const rfc = toRfc3339(v.effective_from);
        if (rfc === null) {
          return {
            kind: 'invalid',
            message: 'That is not a date and time.',
            field: 'effective_from' as const,
          };
        }
        effectiveFrom = rfc;
      }

      const entries = siteIds.map((facilityId) => ({
        facility_id: facilityId,
        coffee_form: v.coffee_form,
        model: v.model,
        rate: v.rate.trim(),
        payer: v.payer,
        leg: v.leg,
        ...(v.model === 'per_kg_with_min' ? { minimum_per_trip: v.minimum_per_trip.trim() } : {}),
        ...(v.payer === 'split' ? { farmer_share_percent: v.farmer_share_percent.trim() } : {}),
        ...(v.leg === 'site_to_station'
          ? { destination_facility_id: v.destination_facility_id }
          : {}),
        ...(v.zone.trim() ? { zone: v.zone.trim() } : {}),
        ...(v.vehicle_type ? { vehicle_type: v.vehicle_type } : {}),
        ...(effectiveFrom ? { effective_from: effectiveFrom } : {}),
        ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
      }));

      try {
        const result = await api.post<{ items: TransportRate[] }>(
          `/sessions/${seasonId}/transport-rates`,
          { entries },
        );
        const approved = (result.items ?? []).filter((r) => r.status === 'approved').length;
        setSaved(
          approved === entries.length
            ? `Set for ${entries.length} ${entries.length === 1 ? 'site' : 'sites'}, in force now.`
            : `Proposed for ${entries.length} ${entries.length === 1 ? 'site' : 'sites'}, waiting for approval.`,
        );
        setSiteIds([]);
        onProposed();
        return;
      } catch (e) {
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const toStation = form.values.leg === 'site_to_station';

  const stationOptions = stations.map((s) => ({ value: s.id, label: `${s.name} (${s.code})` }));

  return (
    <Card heading="Set a transport rate">
      <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
        <SitePicker
          sites={pickable}
          selected={siteIds}
          onChange={setSiteIds}
          label="Which sites does this rate apply to?"
          hint="The same rate is usually paid across a cooperative's sites. All of them are proposed together, or none."
        />

        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField
            field={form.field('leg')}
            label="Journey"
            options={TRANSPORT_LEGS}
            hint="Farm to site is a farmer's coffee coming in. Site to station is the whole load going on."
          />
          {toStation ? (
            <SelectField
              field={form.field('destination_facility_id')}
              label="Washing station"
              options={stationOptions}
              placeholder="Choose the destination…"
              hint="Where the load is carried to. A site of type washing station, not a collection site."
            />
          ) : null}
          <SelectField
            field={form.field('coffee_form')}
            label="Coffee"
            options={COFFEE_FORMS}
            hint="Cherry is what farmers carry to a collection site."
          />
          <SelectField
            field={form.field('model')}
            label="Charged"
            options={RATE_MODELS}
            hint="How the fee is worked out from the load."
          />
          <TextField
            field={form.field('rate')}
            label={`Rate${currency ? ` (${currency})` : ''}`}
            inputMode="decimal"
            placeholder="15"
          />
          {form.values.model === 'per_kg_with_min' ? (
            <TextField
              field={form.field('minimum_per_trip')}
              label="Minimum per trip"
              inputMode="decimal"
              placeholder="500"
              hint="So a short, light trip is still worth making."
            />
          ) : null}
          <SelectField
            field={form.field('payer')}
            label="Who pays"
            options={RATE_PAYERS}
            hint="A farmer's share is deducted from what they are paid for the coffee."
          />
          {form.values.payer === 'split' ? (
            <TextField
              field={form.field('farmer_share_percent')}
              label="Farmer's share (%)"
              inputMode="decimal"
              placeholder="25"
              hint="The cooperative carries the rest."
            />
          ) : null}
          {toStation ? null : (
            <>
              <TextField
                field={form.field('zone')}
                label="Zone"
                placeholder="Nyarusiza"
                hint="A village or area within the site, for farmers further out. Leave empty for the whole site."
              />
              <SelectField
                field={form.field('vehicle_type')}
                label="Vehicle"
                options={VEHICLE_TYPES}
                placeholder="Any vehicle"
                hint="Leave it unset unless a particular vehicle is paid differently."
              />
            </>
          )}
          <TextField
            field={form.field('effective_from')}
            label="In force from"
            type="datetime-local"
            hint="Leave empty to apply as soon as it is approved."
          />
          <TextField
            field={form.field('notes')}
            label="Note for the approver"
            placeholder="Agreed with the transporters on…"
          />
        </div>

        {toStation && stations.length === 0 ? (
          <Banner kind="warn">
            This journey needs a washing station to carry the load to, and this organization has
            none yet. Add one on the Washing stations page, or choose the farm-to-site journey
            instead.
          </Banner>
        ) : null}

        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        {saved ? <Banner kind="ok">{saved}</Banner> : null}

        <div>
          <Button type="submit" busy={form.submitting}>
            {siteIds.length > 1 ? `Set for ${siteIds.length} sites` : 'Set rate'}
          </Button>
        </div>
      </form>
    </Card>
  );
}
