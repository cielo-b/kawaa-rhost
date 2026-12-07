/**
 * What one farmer has delivered and been paid, worked out from their deliveries.
 *
 * Reversed and voided deliveries were cancelled, so they count for nothing;
 * everything else (recorded, awaiting a late decision, verified) is coffee the
 * cooperative took in. Amounts are decimal strings and are added as cents.
 */
import type { Delivery } from './models';
import { parseAmount } from './money';
import type { Row } from './dashboard';

export function countedDeliveries(list: Delivery[]): Delivery[] {
  return list.filter((d) => d.status !== 'reversed' && d.status !== 'voided');
}

export interface FarmerStats {
  deliveries: number;
  kg: number;
  /** What the coffee came to, in cents. */
  cents: number;
  /** Average paid per kilo, in cents, or null before any coffee was weighed. */
  avgPerKgCents: number | null;
  /** The latest delivery's timestamp, or null. */
  lastAt: string | null;
}

const when = (d: Delivery) => d.device_recorded_at ?? d.server_received_at ?? '';

export function farmerStats(list: Delivery[]): FarmerStats {
  const live = countedDeliveries(list);
  const kg = live.reduce((t, d) => t + Number(d.total_net_kg ?? 0), 0);
  const cents = live.reduce((t, d) => t + (parseAmount(d.total_amount ?? '') ?? 0), 0);
  const last = live.map(when).filter(Boolean).sort().at(-1) ?? null;
  return {
    deliveries: live.length,
    kg,
    cents,
    avgPerKgCents: kg > 0 ? Math.round(cents / kg) : null,
    lastAt: last,
  };
}

/** Kilos per month for the last `months` months, oldest first, empty months included as zero. */
export function kgByMonth(list: Delivery[], months = 12, today = new Date()): Row[] {
  const rows: Row[] = [];
  const index = new Map<string, number>();
  for (let i = months - 1; i >= 0; i--) {
    const d = new Date(today.getFullYear(), today.getMonth() - i, 1);
    const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
    index.set(key, rows.length);
    rows.push({ label: key.slice(2), value: 0 });
  }
  for (const d of countedDeliveries(list)) {
    const at = new Date(when(d));
    if (Number.isNaN(at.getTime())) continue;
    const i = index.get(`${at.getFullYear()}-${String(at.getMonth() + 1).padStart(2, '0')}`);
    if (i !== undefined) rows[i]!.value += Number(d.total_net_kg ?? 0);
  }
  return rows;
}

/** Kilos per grade, biggest first. */
export function kgByGrade(list: Delivery[]): Row[] {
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
