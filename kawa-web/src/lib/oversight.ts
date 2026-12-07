/** How a cooperative's report reads to a regulator. */
import type { OversightCoffeeRow, OversightWarning, RegulatorScope } from './models';

export type OversightTab =
  'report' | 'traceability' | 'stock' | 'farmers' | 'prices' | 'transactions';

/**
 * The detail behind the report. Each needs the data granted to the regulator and the permission for
 * the card it belongs to, as the API requires.
 */
const DETAIL: { id: OversightTab; label: string; scope: RegulatorScope; needs: string[] }[] = [
  {
    id: 'traceability',
    label: 'Traceability',
    scope: 'purchases_stock',
    needs: ['oversight.traceability.view'],
  },
  {
    id: 'stock',
    label: 'Stock by site',
    scope: 'purchases_stock',
    needs: ['oversight.coffee.view'],
  },
  {
    id: 'farmers',
    label: 'Farmers',
    scope: 'farmers_members',
    needs: ['oversight.members.view', 'oversight.records'],
  },
  {
    id: 'prices',
    label: 'Prices',
    scope: 'prices_finance',
    needs: ['oversight.farmer_payments.view'],
  },
  {
    id: 'transactions',
    label: 'Transactions',
    scope: 'prices_finance',
    needs: ['oversight.finance.view'],
  },
];

/** The tabs this person may open on a cooperative: the report always, then the detail they may see. */
export function oversightTabs(
  granted: RegulatorScope[],
  can: (code: string) => boolean,
): { id: OversightTab; label: string }[] {
  return [
    { id: 'report', label: 'Report' },
    ...DETAIL.filter((t) => granted.includes(t.scope) && t.needs.every(can)).map(
      ({ id, label }) => ({ id, label }),
    ),
  ];
}

const FORMS: Record<string, string> = {
  cherry: 'Cherry',
  wet_parchment: 'Wet parchment',
  dry_parchment: 'Dry parchment',
  green: 'Green (dry mill)',
};

/** The name of a form of coffee. */
export const formLabel = (form: string) => FORMS[form] ?? form;

const SITE_TYPES: Record<string, string> = {
  collection_site: 'Collection sites',
  washing_station: 'Washing stations',
  dry_mill: 'Dry mills',
  warehouse: 'Warehouses',
  office: 'Offices',
};

export const siteTypeLabel = (type: string) => SITE_TYPES[type] ?? type;

export const money = (value: string, currency: string) =>
  `${Number(value).toLocaleString('en-US')} ${currency}`;

export const kilos = (value: string) => `${Number(value).toLocaleString('en-US')} kg`;

const plural = (count: number, one: string, many: string) => `${count} ${count === 1 ? one : many}`;

/** One warning as a sentence. */
export function warningText(w: OversightWarning, currency: string): string {
  const amount = money(w.amount ?? '0', currency);
  const kg = kilos(w.kg ?? '0');
  switch (w.kind) {
    case 'price_below_reference':
      return `${plural(w.count, 'approved price is', 'approved prices are')} below the floor price the cooperative recorded. ${kg} bought at such prices.`;
    case 'paid_below_minimum':
      return `${plural(w.count, 'delivery was', 'deliveries were')} bought below your minimum price: ${kg}, ${amount} less than the minimum.`;
    case 'price_below_minimum':
      return `${plural(w.count, 'price in use is', 'prices in use are')} below your minimum price.`;
    case 'farmers_waiting':
      return `${plural(w.count, 'farmer has', 'farmers have')} waited more than ${w.days ?? 0} days to be paid: ${amount}.`;
    case 'workers_waiting':
      return `${plural(w.count, 'daily worker has', 'daily workers have')} waited more than ${w.days ?? 0} days to be paid: ${amount}.`;
    case 'buyers_overdue':
      return `${plural(w.count, 'sale is', 'sales are')} past the date the buyer was to pay: ${amount}.`;
    case 'loans_overdue':
      return `${plural(w.count, 'loan is', 'loans are')} past the date to be repaid: ${amount} still owed.`;
    case 'weight_losses':
      return `${plural(w.count, 'load', 'loads')} lost more weight than allowed: ${kg} missing.`;
    case 'stock_count_differences':
      return `${plural(w.count, 'stock count differs', 'stock counts differ')} from the books by more than allowed: ${kg} in total.`;
  }
}

export interface CoffeeTotal {
  form: string;
  bought: number;
  paid: number;
  added: number;
  sold: number;
  stock: number;
}

/** Kilos added up by form of coffee, in the order the forms first appear. */
export function coffeeTotals(rows: OversightCoffeeRow[]): CoffeeTotal[] {
  const by = new Map<string, CoffeeTotal>();
  for (const r of rows) {
    const t = by.get(r.coffee_form) ?? {
      form: r.coffee_form,
      bought: 0,
      paid: 0,
      added: 0,
      sold: 0,
      stock: 0,
    };
    t.bought += Number(r.bought_kg);
    t.paid += Number(r.bought_amount);
    t.added += Number(r.added_kg);
    t.sold += Number(r.sold_kg);
    t.stock += Number(r.stock_kg);
    by.set(r.coffee_form, t);
  }
  return [...by.values()];
}
