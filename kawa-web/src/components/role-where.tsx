'use client';

import { useId } from 'react';

import { SitePicker } from '@/components/ui/site-picker';
import { FACILITY_TYPES, type Facility, type Permission, type Role } from '@/lib/models';
import { worksAt } from '@/lib/role-levels';
import {
  kindOf,
  levelsFor,
  pickKind,
  sitesOfKind,
  type PlaceKind,
  type RoleRow,
} from '@/lib/role-rows';
import { groupByModule } from '@/lib/roles';

export const placeKindLabel = (kind: PlaceKind): string =>
  kind === 'organization'
    ? 'Whole organization'
    : (FACILITY_TYPES.find((t) => t.value === kind)?.label ?? kind);

/** The level somebody works at, then which sites of that type, one or more. */
export function LevelPicker({
  row,
  sites,
  onChange,
  wholeOrganization = true,
}: {
  row: RoleRow;
  sites: Facility[];
  onChange: (row: RoleRow) => void;
  /** Whether the whole organization can be chosen. A station's manager gives roles at sites only. */
  wholeOrganization?: boolean;
}) {
  const id = useId();
  const kind = kindOf(row, sites);
  const choices = kind && kind !== 'organization' ? sitesOfKind(sites, kind, row.places) : [];
  const typeName = kind ? placeKindLabel(kind).toLowerCase() : '';

  return (
    <div className="flex w-full flex-col gap-3">
      <fieldset>
        <legend className="mb-1.5 text-sm font-semibold text-ink">Level</legend>
        <div className="flex flex-wrap gap-2">
          {levelsFor(row, sites, wholeOrganization).map((k) => (
            <label
              key={k}
              className={`cursor-pointer rounded-full border px-4 py-1.5 text-sm font-semibold ${
                kind === k
                  ? 'border-transparent bg-brand text-white'
                  : 'border-line bg-white text-ink hover:bg-brand-soft'
              } has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2`}
            >
              <input
                type="radio"
                name={`${id}-kind`}
                className="sr-only"
                checked={kind === k}
                onChange={() => onChange(pickKind(row.roleCode, k, sites))}
              />
              {placeKindLabel(k)}
            </label>
          ))}
        </div>
      </fieldset>

      {!kind || kind === 'organization' ? null : (
        <SitePicker
          sites={choices}
          selected={row.places}
          onChange={(places) => onChange({ ...row, kind, places })}
          label={`Which ${typeName}s`}
          hint={
            kind === 'washing_station'
              ? 'Tick one or more. A station includes the collection sites in its branch.'
              : 'Tick one or more.'
          }
        />
      )}
    </div>
  );
}

/** What a role allows, with the permissions that do nothing at this level marked. */
export function RoleAllows({
  role,
  level,
  catalogue,
}: {
  role: Role;
  level: PlaceKind | undefined;
  catalogue: Permission[];
}) {
  const groups = groupByModule(role.permissions, catalogue, () => true);
  const working = role.permissions.filter((p) => worksAt(p, level)).length;

  return (
    <details className="text-sm">
      <summary className="cursor-pointer font-semibold text-brand-dark">
        Permissions ({working}
        {working < role.permissions.length ? ` of ${role.permissions.length} at this level` : ''})
      </summary>
      <div className="mt-2 flex flex-col gap-2">
        {groups.map((g) => (
          <div key={g.module}>
            <p className="text-xs font-semibold text-muted uppercase">{g.module}</p>
            <ul className="list-disc pl-5">
              {g.permissions.map((p) => (
                <li key={p.code} className={worksAt(p.code, level) ? 'text-ink' : 'text-muted'}>
                  {p.description}
                  {worksAt(p.code, level) ? '' : ' (whole organization only)'}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>
    </details>
  );
}
