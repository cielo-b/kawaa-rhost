/**
 * Reading what a washing station holds: the loads its receptionist has weighed,
 * added up by grade, and the loads still on the road.
 */
import type { Dispatch } from './models';

export interface GradeStock {
  /** The grade's name, or null for kilos weighed only as a total. */
  name: string | null;
  kg: number;
}

const kg = (value: string | null | undefined): number => {
  const n = Number(value);
  return Number.isFinite(n) ? n : 0;
};

export function weighed(loads: Dispatch[]): Dispatch[] {
  return loads.filter((l) => l.status === 'received');
}

export function onTheWay(loads: Dispatch[]): Dispatch[] {
  return loads.filter((l) => l.status === 'in_transit');
}

export function totalKg(loads: Dispatch[]): number {
  return weighed(loads).reduce((sum, l) => sum + kg(l.received_kg), 0);
}

/**
 * The weighed kilos per grade, largest first. Kilos a load's grade lines do not
 * account for (weighed as a total only) are kept apart under a null name.
 */
export function stockByGrade(loads: Dispatch[]): GradeStock[] {
  const byName = new Map<string, number>();
  let ungraded = 0;
  for (const load of weighed(loads)) {
    let graded = 0;
    for (const line of load.lines ?? []) {
      const k = kg(line.received_kg);
      graded += k;
      byName.set(line.grade_name, (byName.get(line.grade_name) ?? 0) + k);
    }
    ungraded += Math.max(0, kg(load.received_kg) - graded);
  }
  const stock: GradeStock[] = [...byName].map(([name, k]) => ({ name, kg: k }));
  stock.sort((a, b) => b.kg - a.kg);
  if (ungraded > 0.0005) stock.push({ name: null, kg: ungraded });
  return stock;
}

export function formatKg(value: number): string {
  return `${value.toLocaleString('en-US', { maximumFractionDigits: 1 })} kg`;
}

/** The day a load counts on: when it was weighed, or when it was sent if it still travels. */
export function loadDay(load: Dispatch): string | null | undefined {
  return load.status === 'received' ? load.received_at : load.dispatched_at;
}

export interface LoadSite {
  id: string;
  name: string;
}

/** The sites these loads were sent from, by name, each once. */
export function sendingSites(loads: Dispatch[]): LoadSite[] {
  const byId = new Map<string, string>();
  for (const l of loads)
    if (l.from_facility_id) byId.set(l.from_facility_id, l.from_facility_name ?? '');
  return [...byId].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name));
}

/**
 * The loads that match what was typed (a slip number, the sending site or the
 * transporter, in any case) and, when one is chosen, the site they came from.
 */
export function filterLoads(
  loads: Dispatch[],
  { search, fromId }: { search: string; fromId: string },
): Dispatch[] {
  const q = search.trim().toLowerCase();
  return loads.filter((l) => {
    if (fromId !== '' && l.from_facility_id !== fromId) return false;
    if (q === '') return true;
    return [l.slip_number, l.from_facility_name, l.transporter_name].some((text) =>
      (text ?? '').toLowerCase().includes(q),
    );
  });
}
