/**
 * What the site forms ask for, which depends on the type of site.
 *
 * A washing station is a branch, so choosing the station a site belongs to is choosing its branch.
 * The station itself is never asked: it gets its own. Nor is a dry mill, which serves them all.
 */
import type { Branch, Facility, FacilityType } from './models';

/** The page that lists sites of this type, which is where its forms lead back to. */
export function siteHome(type: string): { href: string; label: string } {
  if (type === 'washing_station') return { href: '/branches', label: 'washing stations' };
  if (type === 'dry_mill') return { href: '/dry-mill', label: 'dry mill' };
  return { href: '/sites', label: 'sites' };
}

/** The API reads this as "no branch". A washing station left without one is given its own. */
export const NO_BRANCH = '00000000-0000-0000-0000-000000000000';

/** The sites that may belong to a washing station. */
export const belongsToStation = (type: string): boolean =>
  type === 'collection_site' || type === 'warehouse' || type === 'office';

export interface StationChoice {
  id: string;
  /** What choosing it saves: a site belongs to a station through its branch. */
  branchId: string;
  name: string;
  /** Other stations recorded in the same branch, which a site put there feeds too. */
  sharedWith: string;
}

/**
 * The stations to choose from, each listed by itself. A branch the site is already in stays listed
 * even where no active station stands for it, so saving does not move the site.
 */
export function stationChoices(
  sites: Facility[],
  current = '',
  branches: Branch[] = [],
): StationChoice[] {
  const active = sites.filter(
    (s) => s.type === 'washing_station' && s.status === 'active' && s.branch_id,
  );
  const choices = active.map((s) => ({
    id: s.id,
    branchId: s.branch_id as string,
    name: s.name,
    sharedWith: active
      .filter((o) => o.id !== s.id && o.branch_id === s.branch_id)
      .map((o) => o.name)
      .join(' and '),
  }));
  if (current && !choices.some((c) => c.branchId === current)) {
    const name = branches.find((b) => b.id === current)?.name ?? 'Current branch';
    choices.push({ id: current, branchId: current, name, sharedWith: '' });
  }
  return choices;
}

/**
 * The active collection sites that could be put at a station: all of them for a new one, otherwise
 * those not already in its branch. `from` names the station each feeds now.
 */
export function existingSites(
  sites: Facility[],
  branchId = '',
): { site: Facility; from: string }[] {
  const stations = sites.filter((s) => s.type === 'washing_station' && s.branch_id);
  return sites
    .filter(
      (s) =>
        s.type === 'collection_site' &&
        s.status === 'active' &&
        (!branchId || s.branch_id !== branchId),
    )
    .map((site) => ({
      site,
      from: stations
        .filter((s) => s.branch_id === site.branch_id)
        .map((s) => s.name)
        .join(' and '),
    }));
}

export const SITE_TYPE_HINTS: Record<FacilityType, string> = {
  collection_site: 'Where farmers bring their cherry.',
  washing_station: 'Receives loads from collection sites and makes parchment.',
  dry_mill: 'Hulls and sorts parchment into green coffee.',
  warehouse: 'Stores coffee.',
  office: 'Where staff work. No coffee is kept.',
};

export const SITE_EXAMPLES: Record<FacilityType, { name: string; code: string }> = {
  collection_site: { name: 'Kinigi collection site', code: 'S1' },
  washing_station: { name: 'Mushubati washing station', code: 'WS1' },
  dry_mill: { name: 'Main dry mill', code: 'DM1' },
  warehouse: { name: 'Mushubati warehouse', code: 'WH1' },
  office: { name: 'Head office', code: 'HQ' },
};
