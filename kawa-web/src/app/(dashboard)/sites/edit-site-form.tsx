'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, required, useForm } from '@/lib/form';
import type { Facility } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { belongsToStation, NO_BRANCH, type StationChoice } from '@/lib/site-form';

import { StationPicker } from './station-picker';

type Values = {
  name: string;
  status: string;
  admin_area: string;
  branch_id: string;
  lat: string;
  lng: string;
};

const SERVER_FIELDS: Record<string, keyof Values> = {
  name: 'name',
  status: 'status',
  admin_area: 'admin_area',
  branch_id: 'branch_id',
  location: 'lat',
};

const STATUSES = [
  { value: 'active', label: 'Active' },
  { value: 'inactive', label: 'Inactive' },
];

/**
 * Changing a site: what it is called, where it is, which washing station it belongs to,
 * and whether it is still in use.
 *
 * The code and the type are not here, and the API will not change them: a
 * site's code is stamped on every receipt it has ever issued, and its type
 * decides what it may do — a collection site that became a warehouse is a
 * different place, not a renamed one.
 *
 * A site is deactivated rather than deleted, because deliveries, agents and
 * prices all point at it. Inactive keeps the history and stops it being used.
 */
export function EditSiteForm({
  site,
  stations,
  onCancel,
  onSaved,
}: {
  site: Facility;
  stations: StationChoice[];
  onCancel: () => void;
  onSaved: () => void;
}) {
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: {
      name: site.name,
      status: site.status,
      admin_area: site.admin_area ?? '',
      branch_id: site.branch_id ?? '',
      lat: site.location ? String(site.location.lat) : '',
      lng: site.location ? String(site.location.lng) : '',
    },
    rules: {
      name: [required('Give the site a name.'), maxLength(200)],
      status: [required()],
      admin_area: [maxLength(300)],
    },
    onSubmit: async (v) => {
      setFailure('');
      const hasLat = v.lat.trim() !== '';
      const hasLng = v.lng.trim() !== '';
      if (hasLat !== hasLng) {
        return {
          kind: 'required',
          message: 'Enter both latitude and longitude, or leave both empty.',
          field: hasLat ? ('lng' as const) : ('lat' as const),
        };
      }
      let location: { lat: number; lng: number } | undefined;
      if (hasLat && hasLng) {
        const lat = Number(v.lat);
        const lng = Number(v.lng);
        if (!Number.isFinite(lat) || lat < -90 || lat > 90) {
          return {
            kind: 'invalid',
            message: 'Latitude must be between -90 and 90.',
            field: 'lat' as const,
          };
        }
        if (!Number.isFinite(lng) || lng < -180 || lng > 180) {
          return {
            kind: 'invalid',
            message: 'Longitude must be between -180 and 180.',
            field: 'lng' as const,
          };
        }
        location = { lat, lng };
      }
      try {
        await api.patch<Facility>(`/facilities/${site.id}`, {
          name: v.name.trim(),
          status: v.status,
          admin_area: v.admin_area.trim(),
          // The API reads the zero uuid as "no branch", which is how a site is
          // detached and put back under the organization itself.
          branch_id: v.branch_id || NO_BRANCH,
          ...(location ? { location } : {}),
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

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
      <div>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField field={form.field('name')} label="Name" />
          <SelectField
            field={form.field('status')}
            label="Status"
            options={STATUSES}
            hint="Inactive keeps everything recorded here and stops the site being used again."
          />
          {belongsToStation(site.type) && stations.length > 0 ? (
            <StationPicker
              field={form.field('branch_id')}
              label={
                site.type === 'collection_site'
                  ? 'Washing station it feeds'
                  : 'Washing station it belongs to'
              }
              stations={stations}
              hint="Tick one, or none. Its staff will see this site."
            />
          ) : null}
          <TextField
            field={form.field('admin_area')}
            label="Area"
            placeholder="Musanze / Kinigi"
            hint="District, sector or cell."
          />
        </div>
        <p className="mt-4 text-sm text-muted">
          The code ({site.code}) and the type cannot be changed: the code is on every receipt this
          site has issued, and the type decides what the site may do.
        </p>
      </div>

      <fieldset>
        <legend className="mb-2 text-sm font-bold text-ink">Location</legend>
        <p className="mb-4 text-sm text-muted">
          Optional, in decimal degrees. It is used to show the site on a map and to sanity-check
          where deliveries were recorded.
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            field={form.field('lat')}
            label="Latitude"
            inputMode="decimal"
            placeholder="-1.4985"
          />
          <TextField
            field={form.field('lng')}
            label="Longitude"
            inputMode="decimal"
            placeholder="29.5962"
          />
        </div>
      </fieldset>

      {failure ? <Banner kind="danger">{failure}</Banner> : null}

      <div className="flex gap-2">
        <Button type="submit" busy={form.submitting}>
          Save changes
        </Button>
        <Button variant="ghost" onPress={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
