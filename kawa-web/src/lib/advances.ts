/**
 * Advances from buyers: which to offer when a sale is being paid, and how to describe one.
 *
 * An advance carries the buyer's name as the cooperative wrote it, and a sale carries the name the
 * storekeeper wrote, so the two rarely match letter for letter ("Rwanda Coffee Traders" and "RCT Ltd").
 * The ones whose name matches are offered first and the rest are still there, clearly marked as another
 * buyer's, so nothing the buyer paid is out of reach and nothing is applied to the wrong sale by default.
 */
import { fold } from './search-select';
import type { BuyerAdvance } from './models';
import { formatPrice } from './money';

/** Advances that still hold something for the buyer, oldest first so the oldest money is used first. */
export function holding(advances: BuyerAdvance[]): BuyerAdvance[] {
  return advances
    .filter((a) => a.status === 'open' && Number(a.balance) > 0)
    .sort((a, b) => a.received_at.localeCompare(b.received_at));
}

/** Whether an advance is from the buyer a sale is to: the same words, in either direction, ignoring capitals and accents. */
export function sameBuyer(advanceBuyer: string, saleBuyer: string): boolean {
  const a = fold(advanceBuyer).trim();
  const b = fold(saleBuyer).trim();
  return a !== '' && b !== '' && (a === b || a.includes(b) || b.includes(a));
}

export interface AdvanceChoices {
  /** From the buyer the sale is to. */
  theirs: BuyerAdvance[];
  /** From anybody else. */
  others: BuyerAdvance[];
}

export function choicesFor(advances: BuyerAdvance[], saleBuyer: string): AdvanceChoices {
  const open = holding(advances);
  return {
    theirs: open.filter((a) => sameBuyer(a.buyer, saleBuyer)),
    others: open.filter((a) => !sameBuyer(a.buyer, saleBuyer)),
  };
}

/** One advance as a choice: who paid, when, and how much is still held. */
export function advanceLabel(a: BuyerAdvance): string {
  return `${a.buyer} · ${new Date(a.received_at).toLocaleDateString()} · ${formatPrice(a.balance, a.currency)} held`;
}

/** The most an advance can give a sale: what the sale still owes, or what the advance holds. */
export function mostToApply(outstanding: string, advance: BuyerAdvance | undefined): string {
  if (!advance) return outstanding;
  return Number(advance.balance) < Number(outstanding) ? advance.balance : outstanding;
}

/** Everything still held for buyers, in cents: what the cooperative owes them until it is applied or given back. */
export function heldTotal(advances: BuyerAdvance[]): number {
  return holding(advances).reduce((sum, a) => sum + Math.round(Number(a.balance) * 100), 0);
}
