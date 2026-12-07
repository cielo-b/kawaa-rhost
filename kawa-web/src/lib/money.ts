/**
 * Exact money arithmetic, matching the backend (`internal/platform/money`) and
 * the field app (`kawaa-mobile/src/core/money.ts`).
 *
 * Amounts are integer hundredths of the currency unit ("cents"), so floating
 * point never touches a price. The API exchanges them as decimal strings
 * ("600", "600.50"), which is also why a price must never be put through
 * `Number()` on the way to the server: 0.1 + 0.2 is not a price.
 *
 * The dashboard only reads prices and sends the ones a user typed, so this is
 * the small end of what the other two implement — there is no per-kg
 * multiplication here, because the dashboard never computes a delivery total.
 * If that changes, port `perKg` and `roundTo` from the field app rather than
 * writing them again.
 */

/** Currencies with no minor unit (ISO 4217 exponent 0) used in the region. */
const ZERO_DECIMAL = new Set(['RWF', 'UGX', 'BIF', 'JPY']);

/**
 * What the API accepts as an amount: up to ten digits and two decimals. The
 * screens use it as a form rule, so a price the server would refuse is caught
 * before the request rather than coming back as a field error.
 */
export const AMOUNT_PATTERN = /^\d{1,10}(\.\d{1,2})?$/;

export function isZeroDecimal(currency: string): boolean {
  return ZERO_DECIMAL.has(currency.toUpperCase());
}

/** Parses "600" / "600.5" / "600.50" into cents, or null if it is not an amount. */
export function parseAmount(value: string): number | null {
  const v = value.trim();
  if (!AMOUNT_PATTERN.test(v)) return null;
  const [whole, frac = ''] = v.split('.');
  return Number(whole) * 100 + Number((frac + '00').slice(0, 2));
}

/**
 * The same, for an amount the API derives rather than one a user typed: an
 * agent's cash in hand is issued - returned - spent, so it can come back
 * negative when a float handover was never recorded. Prices and payments never
 * are, which is why `parseAmount` refuses a sign.
 */
export function parseSignedAmount(value: string): number | null {
  const v = value.trim();
  const negative = v.startsWith('-');
  const cents = parseAmount(negative ? v.slice(1) : v);
  return cents === null ? null : negative ? -cents : cents;
}

/** API format: always two decimals ("600.00"). */
export function amountString(cents: number): string {
  const sign = cents < 0 ? '-' : '';
  const c = Math.abs(cents);
  return `${sign}${Math.floor(c / 100)}.${String(c % 100).padStart(2, '0')}`;
}

/**
 * Display format at the currency's precision, with thousands separators:
 * 60000 cents of RWF reads "600", of USD "600.00".
 */
export function formatAmount(cents: number, currency: string): string {
  const units = isZeroDecimal(currency) ? Math.round(cents / 100).toString() : amountString(cents);
  const [whole, frac] = units.split('.');
  const grouped = (whole ?? '0').replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  return frac === undefined ? grouped : `${grouped}.${frac}`;
}

/**
 * One of the API's price strings, ready to show. An unparseable value is shown
 * as it arrived rather than as "0": a price the dashboard cannot read is worth
 * seeing, and inventing a number for it would be worse than odd formatting.
 */
export function formatPrice(apiAmount: string, currency: string): string {
  const cents = parseAmount(apiAmount);
  return cents === null ? apiAmount : formatAmount(cents, currency);
}

/** A price with its currency, as the board and the tables show it: "600 RWF/kg". */
export function formatPerKg(apiAmount: string, currency: string): string {
  return `${formatPrice(apiAmount, currency)} ${currency}/kg`;
}

/**
 * One of the API's price strings as it should sit in a text box: no thousands
 * separators, and no minor unit for a currency that has none.
 *
 * `formatAmount` is for reading — it groups digits, and "36,000" in a number
 * field is not a number. This is for editing, so a price the user is about to
 * adjust starts as "600" rather than "600.00" in Rwanda.
 */
export function editableAmount(apiAmount: string, currency: string): string {
  const cents = parseAmount(apiAmount);
  if (cents === null) return apiAmount;
  if (isZeroDecimal(currency)) return String(Math.round(cents / 100));
  return amountString(cents);
}

/**
 * Whether two amount strings mean the same money. "600", "600.0" and "600.00"
 * are one price, so a form must not treat retyping one of them as a change.
 * Two unreadable values count as equal only when they are the same text.
 */
export function sameAmount(a: string, b: string): boolean {
  const left = parseAmount(a);
  const right = parseAmount(b);
  if (left === null || right === null) return a.trim() === b.trim();
  return left === right;
}

/**
 * Compares two of the API's amount strings, for sorting and for checking a
 * typed price against the regulator's floor before the server does. Returns
 * null when either side is not an amount, so a caller cannot read "unknown" as
 * "equal".
 */
export function compareAmounts(a: string, b: string): number | null {
  const left = parseAmount(a);
  const right = parseAmount(b);
  if (left === null || right === null) return null;
  return left - right;
}

/** Whether `price` is under `reference`, the test the API calls below_reference. */
export function isBelow(price: string, reference: string): boolean {
  const diff = compareAmounts(price, reference);
  return diff !== null && diff < 0;
}

/**
 * The one amount a set of inputs all agree on, or '' when they differ.
 *
 * This is what lets a grid offer a single "all sites" box without keeping a
 * second copy of the state: the box simply shows the value every row shares,
 * and goes blank the moment one row is edited away from the others. Nothing to
 * hold in sync, and nothing that can go stale.
 *
 * "600" and "600.00" are the same amount, so retyping one of them does not make
 * the rows look like they disagree.
 */
export function sharedAmount(values: string[]): string {
  const first = values[0];
  if (first === undefined) return '';
  return values.every((v) => sameAmount(v, first)) ? first : '';
}
