/**
 * The roles being given to a person, as the screens edit them.
 *
 * The API holds one grant per role per site. A person often works at several, so
 * a row is one role with the sites of one type ticked.
 */
import type { FacilityType } from './models';

/** What a role can apply to: the whole organization, or sites of one type. */
export type PlaceKind = 'organization' | FacilityType;

export interface RoleRow {
  roleCode: string;
  /** Where the role applies: site ids, or EVERYWHERE for the whole organization. Empty until chosen. */
  places: string[];
  /** The kind picked, kept while no site of it is chosen yet. */
  kind?: PlaceKind | undefined;
}

interface Site {
  id: string;
  type: FacilityType;
  status: string;
}

export interface Grant {
  role_code: string;
  facility_id?: string;
}

/** The place that stands for the whole organization. */
export const EVERYWHERE = '';

/** A row as it starts: nowhere chosen, so that the whole organization is never given by default. */
export const newRow = (roleCode = ''): RoleRow => ({ roleCode, places: [] });

/** The sites of one type that can be chosen: the active ones, and anywhere the role is already held. */
export function sitesOfKind<T extends Site>(sites: T[], kind: PlaceKind, places: string[]): T[] {
  return sites.filter((s) => s.type === kind && (s.status === 'active' || places.includes(s.id)));
}

/** What a row applies to, or undefined when nothing has been picked. */
export function kindOf(row: RoleRow, sites: Site[]): PlaceKind | undefined {
  if (row.places.includes(EVERYWHERE)) return 'organization';
  return sites.find((s) => s.id === row.places[0])?.type ?? row.kind;
}

/** The levels somebody can work at here: the whole organization, and each type of site it has. */
export function levelsFor(row: RoleRow, sites: Site[], wholeOrganization = true): PlaceKind[] {
  const types: FacilityType[] = ['washing_station', 'collection_site', 'dry_mill'];
  const current = kindOf(row, sites);
  const offered: PlaceKind[] = [
    ...(wholeOrganization ? (['organization'] as const) : []),
    ...types.filter((t) => sitesOfKind(sites, t, row.places).length > 0),
  ];
  return current && !offered.includes(current) ? [...offered, current] : offered;
}

/** The row after picking a kind. Where there is only one site of it, that site is chosen too. */
export function pickKind(roleCode: string, kind: PlaceKind, sites: Site[]): RoleRow {
  if (kind === 'organization') return { roleCode, kind, places: [EVERYWHERE] };
  const [only, ...others] = sitesOfKind(sites, kind, []);
  return { roleCode, kind, places: only && others.length === 0 ? [only.id] : [] };
}

/**
 * The rows for what somebody holds: one for each role and type of site. Holding a role everywhere
 * covers any site it is also held at.
 */
export function rowsFrom(
  held: { code: string; facility_id: string | null }[],
  sites: Site[],
): RoleRow[] {
  const typeOf = (place: string) => sites.find((s) => s.id === place)?.type ?? place;
  const everywhere = new Set(held.filter((r) => r.facility_id === null).map((r) => r.code));
  const rows = new Map<string, RoleRow>();
  for (const r of held) {
    const place = everywhere.has(r.code) ? EVERYWHERE : (r.facility_id ?? EVERYWHERE);
    const key = `${r.code}@${place === EVERYWHERE ? EVERYWHERE : typeOf(place)}`;
    const row = rows.get(key);
    if (!row) rows.set(key, { roleCode: r.code, places: [place] });
    else if (!row.places.includes(place)) row.places.push(place);
  }
  return [...rows.values()];
}

/** One grant for each role at each of its places. Rows with no role are left out. */
export function grantsFrom(rows: RoleRow[]): Grant[] {
  return rows
    .filter((r) => r.roleCode !== '')
    .flatMap((r) =>
      r.places.map((p) => ({ role_code: r.roleCode, ...(p ? { facility_id: p } : {}) })),
    );
}

/** Why these rows cannot be saved, or null when they can. */
export function rowsProblem(
  rows: RoleRow[],
  needsDryMill: (roleCode: string) => boolean,
): string | null {
  const chosen = rows.filter((r) => r.roleCode !== '');
  if (
    chosen.some(
      (r) => needsDryMill(r.roleCode) && (r.places.length === 0 || r.places.includes(EVERYWHERE)),
    )
  ) {
    return 'Choose the dry mill site for the dry mill role.';
  }
  if (chosen.some((r) => r.places.length === 0)) {
    return 'Choose where each role applies, and tick a site if it is not the whole organization.';
  }
  if (rows.some((r) => r.roleCode === '' && r.kind !== undefined)) {
    return 'Choose a role for each level, or remove the row.';
  }
  const grants = grantsFrom(chosen);
  if (new Set(grants.map((g) => `${g.role_code}@${g.facility_id ?? ''}`)).size !== grants.length) {
    return 'The same role is listed twice for the same place.';
  }
  return null;
}
