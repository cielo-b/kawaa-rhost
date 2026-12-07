/**
 * What one transporter has carried, worked out from the loads they took to a
 * washing station and the trips that brought farmers' coffee to a site.
 *
 * Loads count once sent; weights come as strings and kilos are plain numbers
 * because they are never paid out. A load not yet weighed at the station has
 * no received weight, and is counted as in transit rather than as a loss.
 */
import type { Row } from './dashboard';
import type { Dispatch, Trip } from './models';

export interface LoadStats {
  loads: number;
  sentKg: number;
  receivedKg: number;
  inTransit: number;
  /** Loads weighed at the station that lost more than the tolerance or were flagged. */
  flagged: number;
  /** Share of the weighed loads' sent kilos that arrived, or null before any was weighed. */
  arrivedPercent: number | null;
}

export function loadStats(list: Dispatch[]): LoadStats {
  const received = list.filter((d) => d.status === 'received');
  const sentWeighed = received.reduce((t, d) => t + Number(d.dispatched_kg ?? 0), 0);
  const receivedKg = received.reduce((t, d) => t + Number(d.received_kg ?? 0), 0);
  return {
    loads: list.length,
    sentKg: list.reduce((t, d) => t + Number(d.dispatched_kg ?? 0), 0),
    receivedKg,
    inTransit: list.filter((d) => d.status === 'in_transit').length,
    flagged: list.filter(
      (d) => d.variance_status === 'flagged' || d.variance_status === 'transporter_liable',
    ).length,
    arrivedPercent: sentWeighed > 0 ? Math.round((receivedKg / sentWeighed) * 1000) / 10 : null,
  };
}

/** Kilos sent per week, oldest first, labelled by the week's Monday (month-day). */
export function loadKgByWeek(list: Dispatch[], keep = 16): Row[] {
  const by = new Map<string, number>();
  for (const d of list) {
    const at = new Date(d.dispatched_at ?? '');
    if (Number.isNaN(at.getTime())) continue;
    const monday = new Date(
      at.getFullYear(),
      at.getMonth(),
      at.getDate() - ((at.getDay() + 6) % 7),
    );
    const key = `${monday.getFullYear()}-${String(monday.getMonth() + 1).padStart(2, '0')}-${String(monday.getDate()).padStart(2, '0')}`;
    by.set(key, (by.get(key) ?? 0) + Number(d.dispatched_kg ?? 0));
  }
  return [...by]
    .sort(([a], [b]) => a.localeCompare(b))
    .slice(-keep)
    .map(([k, value]) => ({ label: k.slice(5), value }));
}

/** Kilos sent per route ("Site → Station"), biggest first. */
export function kgByRoute(list: Dispatch[]): Row[] {
  const by = new Map<string, number>();
  for (const d of list) {
    const route = `${d.from_facility_name ?? '?'} → ${d.to_facility_name ?? '?'}`;
    by.set(route, (by.get(route) ?? 0) + Number(d.dispatched_kg ?? 0));
  }
  return [...by]
    .map(([label, value]) => ({ label, value }))
    .filter((r) => r.value > 0)
    .sort((a, b) => b.value - a.value);
}

export interface TripStats {
  trips: number;
  handedOver: number;
  farmersServed: number;
  kg: number;
}

/** Pickup trips: how many, how many are handed over, and the farmers' coffee on them (cancelled pickups left out). */
export function tripStats(trips: Trip[]): TripStats {
  const pickups = trips.flatMap((t) => (t.pickups ?? []).filter((p) => p.status !== 'cancelled'));
  return {
    trips: trips.length,
    handedOver: trips.filter((t) => t.status === 'handed_over').length,
    farmersServed: new Set(pickups.map((p) => p.farmer_id)).size,
    kg: pickups.reduce((t, p) => t + Number(p.pickup_weight_kg ?? 0), 0),
  };
}
