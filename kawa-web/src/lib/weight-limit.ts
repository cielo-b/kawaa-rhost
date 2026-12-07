/**
 * The weight difference allowed before a weighing is flagged:
 *
 *   percent of the sent weight, at least the minimum, at most the maximum
 *
 * The API decides every real weighing (transport.WeightLimit); this is the same
 * sum, so the settings screen can show what a limit means before it is saved.
 * Whole grams and hundredths of a percent, like the server, so no floating
 * point decides a boundary.
 */

export interface WeightLimitValues {
  percent: string;
  minKg: string;
  maxKg: string;
}

/** A percentage the API accepts: 0 to 50 with at most two decimals. */
export const PERCENT_PATTERN = /^(50(\.0{1,2})?|([0-9]|[1-4][0-9])(\.\d{1,2})?)$/;
/** A weight in kg the API accepts, to the gram. */
export const KG_PATTERN = /^\d{1,6}(\.\d{1,3})?$/;

/** "1.5" kg → 1500 g, or null when it is not a weight. */
function grams(kg: string): number | null {
  const v = kg.trim();
  if (!KG_PATTERN.test(v)) return null;
  const [whole, frac = ''] = v.split('.');
  return Number(whole) * 1000 + Number((frac + '000').slice(0, 3));
}

/**
 * The allowed difference in grams for a sent weight, or null while what is
 * typed cannot be a limit (not a number, or a minimum above the maximum).
 */
export function allowedGrams(values: WeightLimitValues, sentKg: number): number | null {
  const percent = values.percent.trim();
  if (!PERCENT_PATTERN.test(percent)) return null;
  const min = values.minKg.trim() === '' ? null : grams(values.minKg);
  const max = values.maxKg.trim() === '' ? null : grams(values.maxKg);
  if (values.minKg.trim() !== '' && min === null) return null;
  if (values.maxKg.trim() !== '' && max === null) return null;
  if (min !== null && max !== null && min > max) return null;

  let allowed = Math.floor((sentKg * 1000 * Math.round(Number(percent) * 100)) / 10_000);
  if (min !== null && allowed < min) allowed = min;
  if (max !== null && allowed > max) allowed = max;
  return allowed;
}

/** 6400 g → "6.4 kg". */
export function kgText(g: number): string {
  return `${(g / 1000).toLocaleString('en-US', { maximumFractionDigits: 3 })} kg`;
}

/** An API weight ("0.500") as somebody would type it ("0.5"). */
export function editableKg(value: string | null): string {
  return value === null ? '' : String(Number(value));
}
