'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Tag } from '@/components/ui/layout';
import { Modal } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { eudrNote } from '@/lib/farmers';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import type { Farm } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

/**
 * A farmer's plots: how much land, how many trees, which varieties.
 *
 * Plots are their own records at the API — `POST /farmers/{id}/farms` and
 * `PATCH .../farms/{farmId}` — rather than fields on the farmer, because a
 * farmer usually has several and each is traced separately. That is also why
 * they are not part of the form above: saving the farmer's name should not
 * depend on a plot being valid, and each plot saves on its own.
 *
 * EUDR is why the tree count and area matter beyond curiosity: a buyer in the
 * EU has to show where coffee was grown, and the API flags a plot that cannot
 * yet prove it. Nothing is blocked — a registrar standing in a field may not
 * have the boundary — but the flag says what is still owed.
 */
export function Plots({
  farmerId,
  farms,
  onChanged,
}: {
  farmerId: string;
  farms: Farm[];
  onChanged: () => void;
}) {
  /** Which plot is open for editing, or 'new' for the empty form. */
  const [editing, setEditing] = useState<string | null>(null);

  return (
    <Card heading="Plots">
      {farms.length === 0 ? (
        <p className="text-sm text-muted">
          No plot recorded. A plot is what ties this farmer&rsquo;s coffee to a piece of land, which
          is what an EU buyer asks for.
        </p>
      ) : (
        <Table caption="This farmer's plots">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Plot
              </th>
              <th scope="col" className={TH}>
                Trees
              </th>
              <th scope="col" className={TH}>
                Area
              </th>
              <th scope="col" className={TH}>
                Varieties
              </th>
              <th scope="col" className={TH}>
                EUDR
              </th>
              <th scope="col" className={TH}>
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {farms.map((f) => (
              <tr key={f.id}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {f.name}
                  {f.status !== 'active' ? (
                    <span className="ml-2">
                      <Tag kind="info">{f.status}</Tag>
                    </span>
                  ) : null}
                </th>
                <td className={TD}>
                  {f.tree_count === null ? <span className="text-muted">—</span> : f.tree_count}
                </td>
                <td className={TD}>
                  {f.area_hectares === null ? (
                    <span className="text-muted">—</span>
                  ) : (
                    `${f.area_hectares} ha`
                  )}
                </td>
                <td className={`${TD} text-muted`}>
                  {f.varieties.length ? f.varieties.join(', ') : '—'}
                </td>
                <td className={TD}>
                  {f.eudr_status === 'ok' ? (
                    <Tag kind="ok">Complete</Tag>
                  ) : (
                    <Tag kind="warn">
                      {f.eudr_status === 'location_required' ? 'Needs GPS' : 'Needs boundary'}
                    </Tag>
                  )}
                </td>
                <td className={`${TD} text-right whitespace-nowrap`}>
                  <Button variant="ghost" size="sm" onPress={() => setEditing(f.id)}>
                    Edit
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}

      {/* The plot being edited or added, in a dialog. */}
      {farms.map((f) =>
        editing === f.id ? (
          <Modal key={`form-${f.id}`} label={`Edit ${f.name}`} onClose={() => setEditing(null)}>
            <PlotForm
              farmerId={farmerId}
              farm={f}
              onSaved={() => {
                setEditing(null);
                onChanged();
              }}
              onCancel={() => setEditing(null)}
            />
          </Modal>
        ) : null,
      )}

      {editing === 'new' ? (
        <Modal label="New plot" onClose={() => setEditing(null)}>
          <PlotForm
            farmerId={farmerId}
            farm={null}
            onSaved={() => {
              setEditing(null);
              onChanged();
            }}
            onCancel={() => setEditing(null)}
          />
        </Modal>
      ) : null}

      <div className="mt-4">
        <Button variant="secondary" size="sm" onPress={() => setEditing('new')}>
          Add a plot
        </Button>
      </div>
    </Card>
  );
}

type Values = {
  name: string;
  tree_count: string;
  area_hectares: string;
  varieties: string;
  altitude_m: string;
  lat: string;
  lng: string;
  status: string;
};

const STATUSES = [
  { value: 'active', label: 'Active' },
  { value: 'inactive', label: 'Inactive' },
];

/**
 * One plot, added or corrected.
 *
 * Coordinates are here because they are what clears the EUDR flag for a small
 * plot. A boundary is not: drawing a polygon needs a map, which this dashboard
 * does not have, so a plot of 4 hectares or more is flagged here and mapped in
 * the field app.
 */
function PlotForm({
  farmerId,
  farm,
  onSaved,
  onCancel,
}: {
  farmerId: string;
  /** Null when adding. */
  farm: Farm | null;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const [failure, setFailure] = useState('');

  const form = useForm<Values>({
    initial: {
      name: farm?.name ?? '',
      tree_count: farm?.tree_count === null || farm === null ? '' : String(farm.tree_count),
      area_hectares: farm?.area_hectares ?? '',
      varieties: farm?.varieties.join(', ') ?? '',
      altitude_m: farm?.altitude_m === null || farm === null ? '' : String(farm.altitude_m),
      lat: farm?.location ? String(farm.location.lat) : '',
      lng: farm?.location ? String(farm.location.lng) : '',
      status: farm?.status ?? 'active',
    },
    rules: {
      name: [required('Give the plot a name.'), maxLength(120)],
      tree_count: [pattern(/^\d{1,8}$/, 'A whole number of trees.')],
      area_hectares: [pattern(/^\d{1,8}(\.\d{1,4})?$/, 'A number of hectares, like 1.5.')],
      altitude_m: [pattern(/^\d{1,4}$/, 'Metres above sea level, up to 6000.')],
      status: [required()],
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

      const varieties = v.varieties
        .split(',')
        .map((x) => x.trim())
        .filter(Boolean);

      const body = {
        name: v.name.trim(),
        ...(v.tree_count.trim() ? { tree_count: Number(v.tree_count) } : {}),
        ...(v.area_hectares.trim() ? { area_hectares: v.area_hectares.trim() } : {}),
        ...(varieties.length ? { varieties } : {}),
        ...(v.altitude_m.trim() ? { altitude_m: Number(v.altitude_m) } : {}),
        ...(location ? { location } : {}),
      };

      try {
        if (farm) {
          await api.patch<Farm>(`/farmers/${farmerId}/farms/${farm.id}`, {
            ...body,
            status: v.status,
          });
        } else {
          await api.post<Farm>(`/farmers/${farmerId}/farms`, body);
        }
        onSaved();
        return;
      } catch (e) {
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const outstanding = farm ? eudrNote(farm.eudr_status) : null;

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-4 p-5" noValidate>
      <h3 className="text-sm font-bold text-ink">{farm ? `Edit ${farm.name}` : 'New plot'}</h3>

      {outstanding ? <Banner kind="warn">{outstanding}</Banner> : null}

      <div className="grid gap-4 sm:grid-cols-2">
        <TextField field={form.field('name')} label="Plot name" placeholder="Hill plot" />
        <TextField
          field={form.field('tree_count')}
          label="Number of trees"
          inputMode="numeric"
          placeholder="2400"
          hint="Roughly how many coffee trees are on this plot."
        />
        <TextField
          field={form.field('area_hectares')}
          label="Area (hectares)"
          inputMode="decimal"
          placeholder="1.5"
          hint="4 hectares or more needs a mapped boundary, which is drawn in the field app."
        />
        <TextField
          field={form.field('varieties')}
          label="Varieties"
          placeholder="Bourbon, Jackson"
          hint="Separated by commas."
        />
        <TextField
          field={form.field('altitude_m')}
          label="Altitude (m)"
          inputMode="numeric"
          placeholder="1800"
        />
        {farm ? (
          <SelectField
            field={form.field('status')}
            label="Status"
            options={STATUSES}
            hint="Inactive keeps the plot and its history and stops it being used."
          />
        ) : null}
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <TextField
          field={form.field('lat')}
          label="Latitude"
          inputMode="decimal"
          placeholder="-1.4985"
          hint="Coordinates are what clear the EUDR flag on a small plot."
        />
        <TextField
          field={form.field('lng')}
          label="Longitude"
          inputMode="decimal"
          placeholder="29.5962"
        />
      </div>

      {failure ? <Banner kind="danger">{failure}</Banner> : null}

      <div className="flex gap-2">
        <Button type="submit" size="sm" busy={form.submitting}>
          {farm ? 'Save plot' : 'Add plot'}
        </Button>
        <Button variant="ghost" size="sm" disabled={form.submitting} onPress={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
