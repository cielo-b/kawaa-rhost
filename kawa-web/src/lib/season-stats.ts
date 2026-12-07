/**
 * What one buying season has bought, worked out from its deliveries.
 *
 * Cancelled deliveries (reversed, voided) count for nothing, as on a farmer's
 * profile. Amounts are decimal strings added as cents.
 */
import type { Row } from './dashboard';
import { countedDeliveries } from './farmer-stats';
import type { Delivery } from './models';
import { parseAmount } from './money';

export interface SeasonStats {
  deliveries: number;
  farmers: number;
  kg: number;
  cents: number;
  avgPerKgCents: number | null;
  /** Deliveries waiting for somebody to look at them (late, or recorded with review reasons). */
  needsReview: number;
}

export function seasonStats(list: Delivery[]): SeasonStats {
  const live = countedDeliveries(list);
  const kg = live.reduce((t, d) => t + Number(d.total_net_kg ?? 0), 0);
  const cents = live.reduce((t, d) => t + (parseAmount(d.total_amount ?? '') ?? 0), 0);
  return {
    deliveries: live.length,
    farmers: new Set(live.map((d) => d.farmer_id)).size,
    kg,
    cents,
    avgPerKgCents: kg > 0 ? Math.round(cents / kg) : null,
    needsReview: live.filter(
      (d) =>
        d.status === 'late_pending' ||
        (d.status === 'recorded' && (d.review_reasons?.length ?? 0) > 0),
    ).length,
  };
}

function group(
  list: Delivery[],
  key: (d: Delivery) => string,
  value: (d: Delivery) => number,
): Row[] {
  const by = new Map<string, number>();
  for (const d of countedDeliveries(list)) by.set(key(d), (by.get(key(d)) ?? 0) + value(d));
  return [...by]
    .map(([label, v]) => ({ label, value: v }))
    .filter((r) => r.value > 0)
    .sort((a, b) => b.value - a.value);
}

const kgOf = (d: Delivery) => Number(d.total_net_kg ?? 0);

/** Kilos per site; `names` maps a facility id to its name. */
export function kgBySite(list: Delivery[], names: Record<string, string>): Row[] {
  return group(list, (d) => names[d.facility_id ?? ''] ?? d.facility_code ?? 'Unknown site', kgOf);
}

/** The farmers who delivered most. */
export function topFarmers(list: Delivery[], keep = 6): Row[] {
  return group(list, (d) => d.farmer_name ?? d.farmer_number ?? 'Unknown', kgOf).slice(0, keep);
}

export function kgByGradeSeason(list: Delivery[]): Row[] {
  const by = new Map<string, number>();
  for (const d of countedDeliveries(list))
    for (const l of d.lines ?? []) {
      const g = l.grade_code ?? 'No grade';
      by.set(g, (by.get(g) ?? 0) + Number(l.net_kg ?? 0));
    }
  return [...by]
    .map(([label, value]) => ({ label, value }))
    .filter((r) => r.value > 0)
    .sort((a, b) => b.value - a.value);
}

/** Kilos per calendar week of buying, oldest first, only the weeks that had any, at most the last `keep`. */
export function kgByWeek(list: Delivery[], keep = 16): Row[] {
  const by = new Map<string, number>();
  for (const d of countedDeliveries(list)) {
    const at = new Date(d.device_recorded_at ?? d.server_received_at ?? '');
    if (Number.isNaN(at.getTime())) continue;
    // The Monday of that week, in the browser's time zone.
    const monday = new Date(
      at.getFullYear(),
      at.getMonth(),
      at.getDate() - ((at.getDay() + 6) % 7),
    );
    const key = `${String(monday.getMonth() + 1).padStart(2, '0')}-${String(monday.getDate()).padStart(2, '0')}`;
    const sortKey = `${monday.getFullYear()}-${key}`;
    by.set(sortKey, (by.get(sortKey) ?? 0) + kgOf(d));
  }
  return [...by]
    .sort(([a], [b]) => a.localeCompare(b))
    .slice(-keep)
    .map(([k, value]) => ({ label: k.slice(5), value }));
}

/** Kilos per season; `names` maps a session id to its name. */
export function kgBySeason(list: Delivery[], names: Record<string, string>): Row[] {
  return group(list, (d) => names[d.session_id ?? ''] ?? 'Unknown season', kgOf);
}
