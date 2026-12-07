/**
 * Reading approval rules: how a rule is put in words, how an approval stands, and what the signed-in
 * person may do about it.
 *
 * The API decides all of it; this keeps the screen from offering what it would refuse, and says in plain
 * words how many people are needed and who.
 */
import type { ApprovalBand, ApprovalContact, ApprovalKind, ApprovalProgress } from './models';
import { formatPrice } from './money';

export const APPROVAL_KINDS: { value: ApprovalKind; label: string; hint: string }[] = [
  {
    value: 'expense',
    label: 'Expenses',
    hint: 'What the cooperative spends, recorded as an expense.',
  },
  {
    value: 'cash_out',
    label: 'Cash out',
    hint: 'Money paid out from the cash book, above the amount that needs no approval.',
  },
  {
    value: 'farmer_payment',
    label: 'Farmer payments',
    hint: 'Paying farmers what they are owed for the coffee they delivered.',
  },
  {
    value: 'second_payment',
    label: 'Second payments',
    hint: 'A second payment to farmers once the coffee is sold.',
  },
];

/** The bands of one kind, lowest amount first. */
export function bandsOf(bands: ApprovalBand[], kind: ApprovalKind): ApprovalBand[] {
  return bands
    .filter((b) => b.kind === kind)
    .sort((a, b) => Number(a.min_amount) - Number(b.min_amount));
}

const names = (people: { name: string }[]) => people.map((p) => p.name).join(', ');

/** Who must approve, in words. */
export function whoText(
  band: Pick<ApprovalBand, 'required' | 'require_all' | 'approvers'>,
): string {
  const list = band.approvers;
  if (list.length === 0) {
    return band.required === 1
      ? 'One approver, anyone who may approve'
      : `${band.required} different approvers, anyone who may approve`;
  }
  if (band.require_all) return `Everyone on the list: ${names(list)}`;
  if (band.required === 1) return `Any one of ${names(list)}`;
  return `${band.required} of ${names(list)}`;
}

/** Which amounts a band covers, in words, given the start of the next band (or null for the last). */
export function rangeText(minAmount: string, nextMin: string | null, currency: string): string {
  const money = (v: string) => `${formatPrice(v, currency)} ${currency}`;
  const first = Number(minAmount) === 0;
  if (first && nextMin === null) return 'Any amount';
  if (first) return `Up to ${money(nextMin as string)}`;
  if (nextMin === null) return `From ${money(minAmount)}`;
  return `From ${money(minAmount)} up to ${money(nextMin)}`;
}

/** One band as a line: the amounts, then who. */
export function bandLine(bands: ApprovalBand[], index: number, currency: string): string {
  const band = bands[index];
  if (!band) return '';
  const next = bands[index + 1]?.min_amount ?? null;
  return `${rangeText(band.min_amount, next, currency)}: ${whoText(band)}`;
}

/** How a waiting approval stands, for a table cell: "1 of 2 approved". Null when one is enough and nobody has. */
export function progressText(progress: ApprovalProgress | null): string | null {
  if (!progress) return null;
  if (progress.needed === 1 && progress.have === 0) return null;
  const base = `${progress.have} of ${progress.needed} approved`;
  return progress.voters.length > 0 ? `${base}: ${names(progress.voters)}` : base;
}

/** What the signed-in person may do about a waiting approval, beyond holding the permission. */
export interface Say {
  /** They may approve it. */
  approve: boolean;
  /** They may reject it. */
  reject: boolean;
  /** Why not, when that needs saying. */
  why: string | null;
}

/**
 * Whether this person may approve or reject, given how the approval stands. Somebody who has already
 * approved may still reject but not approve twice; somebody not on the list may do neither.
 */
export function sayOn(progress: ApprovalProgress | null, userId: string | null): Say {
  if (!progress || userId === null) return { approve: true, reject: true, why: null };
  if (progress.allowed.length > 0 && !progress.allowed.some((p) => p.id === userId)) {
    return {
      approve: false,
      reject: false,
      why: `Only ${names(progress.allowed)} may decide this.`,
    };
  }
  if (progress.voters.some((p) => p.id === userId)) {
    const more = progress.needed - progress.have;
    return {
      approve: false,
      reject: true,
      why: `You have approved this. It needs ${more === 1 ? 'one more person' : `${more} more people`}.`,
    };
  }
  return { approve: true, reject: true, why: null };
}

/** What to tell somebody whose approval was recorded but is not yet enough. */
export function voteDone(progress: ApprovalProgress | null): string {
  if (!progress) return 'Your approval is recorded.';
  const more = progress.needed - progress.have;
  if (more <= 0) return 'Your approval is recorded.';
  return `Your approval is recorded. It needs ${more === 1 ? 'one more person' : `${more} more people`} before it goes ahead.`;
}

/**
 * Who to call to get something approved: the people who may, without the signed-in person (they cannot
 * approve their own) and without anyone named in `skip`, such as whoever proposed it. Those with a phone
 * come first, since a person with no number cannot be called.
 */
export function callable(
  people: ApprovalContact[] | undefined,
  userId: string | null,
  skip: (string | null)[] = [],
): ApprovalContact[] {
  // An API that predates the list sends none.
  return (people ?? [])
    .filter((p) => p.id !== userId && !skip.includes(p.id))
    .sort((a, b) => Number(b.phone !== null) - Number(a.phone !== null));
}
