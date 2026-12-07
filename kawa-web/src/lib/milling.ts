/** The milling service: screening a client's coffee for a fee. */
import { dateInput } from './datetime';
import type { MillingLot } from './models';

export const LOT_STATUS: Record<string, string> = {
  received: 'Waiting to be screened',
  screened: 'Waiting to be collected',
  released: 'Collected',
  cancelled: 'Cancelled',
};

export interface LotActions {
  screen: boolean;
  pay: boolean;
  /** 'paid' releases a lot that is paid for; 'credit' lets it go with money owed. */
  release: 'paid' | 'credit' | null;
  /** Cancel a lot recorded wrongly, before it is collected. */
  cancel: boolean;
}

/** What may be done to a lot now, as the API allows it. */
export function lotActions(lot: MillingLot, can: (code: string) => boolean): LotActions {
  const owed = Number(lot.balance) > 0;
  const screened = lot.status === 'screened';
  return {
    cancel: (lot.status === 'received' || screened) && can('drymill.correct'),
    screen: lot.status === 'received' && can('drymill.record'),
    pay:
      lot.status !== 'received' &&
      lot.status !== 'cancelled' &&
      owed &&
      can('stock.payment.record'),
    release: !screened
      ? null
      : !owed
        ? can('drymill.record')
          ? 'paid'
          : null
        : can('stock.out.approve')
          ? 'credit'
          : null,
  };
}

export interface LotFilters {
  search: string;
  status: string;
  payment: '' | 'owing' | 'paid';
  /** First and last day received, as a date input gives them. */
  from: string;
  to: string;
}

export const NO_LOT_FILTERS: LotFilters = {
  search: '',
  status: '',
  payment: '',
  from: '',
  to: '',
};

/** Whether money is due on a lot: nothing is until it has been screened. */
const owes = (l: MillingLot) =>
  l.status !== 'received' && l.status !== 'cancelled' && Number(l.balance) > 0;

/** The lots that match every filter given. */
export function filterLots(lots: MillingLot[], f: LotFilters): MillingLot[] {
  const words = f.search.toLowerCase().split(/\s+/).filter(Boolean);
  return lots.filter((l) => {
    const text = [l.number, l.client_name, l.client_contact, l.client_work_address]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    const day = dateInput(new Date(l.received_at));
    return (
      words.every((w) => text.includes(w)) &&
      (!f.status || l.status === f.status) &&
      (!f.payment ||
        (f.payment === 'owing' ? owes(l) : l.status !== 'cancelled' && Number(l.balance) <= 0)) &&
      (!f.from || day >= f.from) &&
      (!f.to || day <= f.to)
    );
  });
}

/** Money still owed on lots already screened. */
export const totalOwed = (lots: MillingLot[]) =>
  lots.filter(owes).reduce((n, l) => n + Math.round(Number(l.balance) * 100), 0) / 100;
