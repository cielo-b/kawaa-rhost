/**
 * Reading a station's stock: how a movement is described, and the filters for
 * the movements and counts lists. Kilos arrive as strings with three decimals
 * ("99.500") and stay strings until shown.
 */
import type { StockCarrier, StockOnHandLine, StockOutRequest, StockMovement } from './models';

/** "99.500" → "99.5 kg"; a negative stays negative. */
export function kgText(apiKg: string): string {
  const n = Number(apiKg);
  if (!Number.isFinite(n)) return apiKg;
  return `${n.toLocaleString('en-US', { maximumFractionDigits: 3 })} kg`;
}

/** The same with a plus sign, for a difference or a movement: "+0.5 kg", "−40 kg". */
export function signedKgText(apiKg: string): string {
  const n = Number(apiKg);
  if (!Number.isFinite(n)) return apiKg;
  if (n === 0) return '0 kg';
  return `${n > 0 ? '+' : '−'}${Math.abs(n).toLocaleString('en-US', { maximumFractionDigits: 3 })} kg`;
}

export const SOURCE_LABELS: Record<StockMovement['source'], string> = {
  load: 'Weighed in',
  manual: 'Taken in by hand',
  grading: 'Weighed into categories',
  cherry_used: 'Cherry used',
  milled: 'Milled',
  send_out: 'Sent out',
  sale: 'Sold',
  count: 'Count adjustment',
};

export const REQUEST_STATUS_LABELS: Record<StockOutRequest['status'], string> = {
  pending: 'Waiting for approval',
  approved: 'Approved',
  rejected: 'Rejected',
};

export const pendingRequests = (list: StockOutRequest[]): number =>
  list.filter((r) => r.status === 'pending').length;

/** What a line of stock is of: "Gold · Cherry", or just the type when it is not by grade. */
export function gradeText(gradeName: string | null, formLabel: string): string {
  return gradeName ? `${gradeName} · ${formLabel}` : `${formLabel} (no grade)`;
}

export type MovementKind = 'all' | StockMovement['kind'];

/** The movements that match what was typed (grade, site, reference, person or carrier) and the kind. */
export function filterMovements<T extends StockMovement>(
  list: T[],
  { search, kind }: { search: string; kind: MovementKind },
): T[] {
  const q = search.trim().toLowerCase();
  return list.filter((m) => {
    if (kind !== 'all' && m.kind !== kind) return false;
    if (q === '') return true;
    return [
      m.grade_name,
      m.counterparty,
      m.reference,
      m.by,
      m.note,
      m.carrier_name,
      m.carrier_plate,
    ].some((t) => (t ?? '').toLowerCase().includes(q));
  });
}

/** What a sale came to: kilos times the price per kg, in whole cents of the currency. */
export function saleCents(kg: string, pricePerKg: string): number | null {
  const k = Number(kg);
  const price = Number(pricePerKg);
  if (!Number.isFinite(k) || !Number.isFinite(price) || k <= 0 || price <= 0) return null;
  return Math.round(k * price * 100);
}

/** A kg amount a person typed: up to six digits and three decimals. */
export const KG_INPUT = /^\d{1,7}(\.\d{1,3})?$/;

/** Who carried it: "Truck Eric · RAD123B", or a dash when nobody was recorded. */
export function carrierText(c: {
  carrier_name: string | null;
  carrier_plate: string | null;
}): string {
  if (!c.carrier_name) return '—';
  return c.carrier_plate ? `${c.carrier_name} · ${c.carrier_plate}` : c.carrier_name;
}

/** How a carrier reads in a list: the name, with the plate and where they come from. */
export function carrierLabel(c: StockCarrier): string {
  const bits = [c.plate, c.source === 'recent' ? 'used before' : null].filter(Boolean);
  return bits.length > 0 ? `${c.name} (${bits.join(', ')})` : c.name;
}

/** What a line of stock is: "Gold · Cherry", or "No grade · Green" when it is not by grade. */
export function stockLineText(
  l: { grade_name: string | null; coffee_form: string },
  formLabel: string,
): string {
  return `${l.grade_name ?? 'No grade'} · ${formLabel}`;
}

export interface StageTotals {
  cherryKg: number;
  driedKg: number;
  /** Sacks of dried coffee, as far as they are known. */
  driedSacks: number;
  /** Whether the sacks of every line of dried coffee are known: if not, the number is "at least". */
  driedSacksKnown: boolean;
  /** Wet parchment and green: everything else held. */
  otherKg: number;
  totalKg: number;
}

/** Where the coffee is along the way, for the summary: cherry waiting, dried coffee in its categories, and the rest. */
export function stageTotals(
  lines: Pick<StockOnHandLine, 'coffee_form' | 'kg' | 'sacks'>[],
): StageTotals {
  const t: StageTotals = {
    cherryKg: 0,
    driedKg: 0,
    driedSacks: 0,
    driedSacksKnown: true,
    otherKg: 0,
    totalKg: 0,
  };
  for (const l of lines) {
    const kg = Number(l.kg) || 0;
    t.totalKg += kg;
    if (l.coffee_form === 'cherry') t.cherryKg += kg;
    else if (l.coffee_form === 'dry_parchment') {
      t.driedKg += kg;
      if (l.sacks === null) t.driedSacksKnown = false;
      else t.driedSacks += l.sacks;
    } else t.otherKg += kg;
  }
  return t;
}

/** A share of a whole as a whole percentage, never negative; 0 when there is no whole. */
export const sharePercent = (part: number, whole: number): number =>
  whole > 0 ? Math.max(0, Math.round((part / whole) * 100)) : 0;

const addKg = (a: string, b: string): string => (Number(a) + Number(b)).toFixed(3);

/**
 * Several stations' stock added together, line by line on grade and coffee form.
 * Sacks stay unknown (null) only when no station knows them.
 */
export function mergeOnHand(list: { lines: StockOnHandLine[]; total_kg: string }[]): {
  lines: StockOnHandLine[];
  total_kg: string;
} {
  const byKey = new Map<string, StockOnHandLine>();
  let total = '0';
  for (const one of list) {
    total = addKg(total, one.total_kg);
    for (const l of one.lines) {
      const key = `${l.grade_id ?? 'none'}|${l.coffee_form}`;
      const have = byKey.get(key);
      byKey.set(
        key,
        have
          ? {
              ...have,
              kg: addKg(have.kg, l.kg),
              sacks:
                have.sacks === null && l.sacks === null ? null : (have.sacks ?? 0) + (l.sacks ?? 0),
              in_kg: addKg(have.in_kg, l.in_kg),
              out_kg: addKg(have.out_kg, l.out_kg),
              used_kg: addKg(have.used_kg, l.used_kg),
              adjusted_kg: addKg(have.adjusted_kg, l.adjusted_kg),
              reserved_kg: addKg(have.reserved_kg, l.reserved_kg),
              reserved_sacks: have.reserved_sacks + l.reserved_sacks,
            }
          : l,
      );
    }
  }
  return { lines: [...byKey.values()], total_kg: total };
}
