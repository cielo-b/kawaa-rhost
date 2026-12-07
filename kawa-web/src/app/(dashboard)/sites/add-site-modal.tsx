'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import { FACILITY_TYPES, labelFor, type Facility, type FacilityType } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import {
  belongsToStation,
  SITE_EXAMPLES,
  SITE_TYPE_HINTS,
  existingSites,
  stationChoices,
} from '@/lib/site-form';

import { StationPicker } from './station-picker';

const INITIAL = {
  code: '',
  name: '',
  type: 'collection_site',
  branch_id: '',
  admin_area: '',
  lat: '',
  lng: '',
};

type Values = typeof INITIAL;

const SERVER_FIELDS: Record<string, keyof Values> = {
  code: 'code',
  name: 'name',
  type: 'type',
  admin_area: 'admin_area',
  branch_id: 'branch_id',
};

/** Adds a place of one type, over the page that lists that type. */
export function AddSiteModal({
  kind,
  sites,
  branchId = '',
  onClose,
  onSaved,
}: {
  kind: FacilityType;
  /** Every site of the organization, for the washing stations to choose from. */
  sites: Facility[];
  /** The washing station already chosen, where the form is opened from one. */
  branchId?: string;
  onClose: () => void;
  /** `unlinked` names the chosen sites that could not be put at a new washing station. */
  onSaved: (created: Facility, unlinked: string[]) => void;
}) {
  /** The existing sites that are to feed a new washing station. */
  const [feeders, setFeeders] = useState<string[]>([]);
  const existing = kind === 'washing_station' ? existingSites(sites) : [];
  const [failure, setFailure] = useState('');
  const stations = stationChoices(sites);
  const title = `Add ${labelFor(FACILITY_TYPES, kind).toLowerCase()}`;

  const form = useForm<Values>({
    initial: { ...INITIAL, type: kind, branch_id: branchId },
    rules: {
      code: [required('Give the site a short code.')],
      name: [required('Give the site a name.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      // Both coordinates or neither: half a position is not a position.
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
        const created = await api.post<Facility>('/facilities', {
          code: v.code.trim(),
          name: v.name.trim(),
          type: v.type,
          ...(v.admin_area.trim() ? { admin_area: v.admin_area.trim() } : {}),
          ...(v.branch_id && belongsToStation(v.type) ? { branch_id: v.branch_id } : {}),
          ...(location ? { location } : {}),
        });
        // The station is saved by now, so a site that cannot be moved is reported rather than
        // failing the form: sending it again would only find the code taken.
        const chosen = existing.filter((e) => feeders.includes(e.site.id));
        const moved = await Promise.allSettled(
          chosen.map((e) =>
            api.patch<Facility>(`/facilities/${e.site.id}`, { branch_id: created.branch_id }),
          ),
        );
        onSaved(
          created,
          chosen.filter((_, i) => moved[i]?.status === 'rejected').map((e) => e.site.name),
        );
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: SERVER_FIELDS[fe.field] ?? ('code' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const example = SITE_EXAMPLES[kind];
  const isCollection = kind === 'collection_site';

  return (
    <Modal label={title} onClose={onClose} error={failure}>
      <ModalBody title={title}>
        <p className="mb-4 text-sm text-muted">{SITE_TYPE_HINTS[kind]}</p>
        <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
          <div>
            <div className="grid gap-4 sm:grid-cols-2">
              <TextField field={form.field('name')} label="Name" placeholder={example.name} />
              <TextField
                field={form.field('code')}
                label="Short code"
                placeholder={example.code}
                hint={
                  isCollection
                    ? 'Short and unique. It is printed in every receipt number from this site.'
                    : 'Short and unique within your organization.'
                }
              />
              {!belongsToStation(kind) ? null : stations.length > 0 ? (
                <StationPicker
                  field={form.field('branch_id')}
                  label={
                    isCollection ? 'Washing station it feeds' : 'Washing station it belongs to'
                  }
                  stations={stations}
                  hint={
                    isCollection
                      ? 'Tick one. Its staff will see this site.'
                      : 'Leave it unticked if every station uses it.'
                  }
                />
              ) : isCollection ? (
                <p className="self-end text-sm text-warn">
                  You have no washing station yet. Add one first to link this site to it, or link it
                  later.
                </p>
              ) : null}
              <TextField
                field={form.field('admin_area')}
                label="Area (optional)"
                placeholder="Musanze / Kinigi"
                hint="District, sector or cell."
              />
            </div>
            {kind === 'washing_station' ? (
              <fieldset className="mt-4">
                <legend className="mb-1.5 text-sm font-semibold text-ink">
                  Collection sites that feed it (optional)
                </legend>
                {existing.length > 0 ? (
                  <div className="grid max-h-60 gap-2 overflow-y-auto sm:grid-cols-2">
                    {existing.map(({ site, from }) => (
                      <label
                        key={site.id}
                        className="flex cursor-pointer items-start gap-3 rounded-field border border-line px-3 py-2 has-checked:border-brand has-checked:bg-brand-soft"
                      >
                        <input
                          type="checkbox"
                          className="mt-1 size-4 shrink-0 accent-brand"
                          checked={feeders.includes(site.id)}
                          onChange={(e) =>
                            setFeeders((now) =>
                              e.target.checked
                                ? [...now, site.id]
                                : now.filter((id) => id !== site.id),
                            )
                          }
                        />
                        <span>
                          <span className="block text-[15px] font-semibold text-ink">
                            {site.name}
                          </span>
                          {from ? (
                            <span className="block text-xs text-warn">
                              Now at {from}; ticking moves it
                            </span>
                          ) : null}
                        </span>
                      </label>
                    ))}
                  </div>
                ) : (
                  <p className="text-sm text-muted">There is no existing collection site yet.</p>
                )}
                <p className="mt-2 text-sm text-muted">
                  Not in the list? After saving, you can add new sites to this station.
                </p>
              </fieldset>
            ) : null}
          </div>

          <details
            open={
              form.field('lat').errors.length + form.field('lng').errors.length > 0 || undefined
            }
          >
            <summary className="cursor-pointer text-sm font-semibold text-ink">
              Map location (optional)
            </summary>
            <p className="my-3 text-sm text-muted">
              In decimal degrees. Used to show the site on a map and to check where deliveries were
              recorded.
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
          </details>

          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              {title}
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
