/**
 * The form that sets how many people must approve a kind of payment, and who.
 *
 * It keeps each rule as a row the person can edit, and turns the rows into what the API takes, or into
 * the words that say what is wrong. The API checks all of it again.
 */
import type { ApprovalBand } from './models';
import { AMOUNT_PATTERN } from './money';

export interface RuleRow {
  /** Where the rule starts, as typed. The first always starts at 0. */
  min: string;
  /** Anyone who may approve, or only the people chosen. */
  who: 'anyone' | 'chosen';
  /** How many different people must approve (anyone, or some of those chosen). */
  count: number;
  /** With chosen people: every one of them must approve. */
  all: boolean;
  /** The people chosen, by user id. */
  people: string[];
}

export const blankRow = (min = ''): RuleRow => ({
  min,
  who: 'anyone',
  count: 1,
  all: false,
  people: [],
});

export function rowsFromBands(bands: ApprovalBand[]): RuleRow[] {
  if (bands.length === 0) return [blankRow('0')];
  return bands.map((b) => ({
    min: String(Number(b.min_amount)),
    who: b.approvers.length > 0 ? 'chosen' : 'anyone',
    count: b.required,
    all: b.require_all,
    people: b.approvers.map((p) => p.id),
  }));
}

/** What is wrong with the rows, in words for the person, or null when they can be sent. */
export function rowsProblem(rows: RuleRow[]): string | null {
  if (rows.length === 0) return null;
  const mins: number[] = [];
  for (const [i, r] of rows.entries()) {
    const n = i + 1;
    if (!AMOUNT_PATTERN.test(r.min.trim()))
      return `Rule ${n}: give the amount it starts at, such as 50000.`;
    mins.push(Number(r.min));
    if (r.who === 'chosen') {
      if (r.people.length === 0) return `Rule ${n}: choose who may approve, or let anyone who may.`;
      if (!r.all && r.count > r.people.length)
        return `Rule ${n}: it asks for ${r.count} approvals but only ${r.people.length} ${r.people.length === 1 ? 'person is' : 'people are'} chosen.`;
    }
  }
  if (mins[0] !== 0) return 'The first rule must start at 0, so every amount is covered.';
  for (let i = 1; i < mins.length; i++) {
    const before = mins[i - 1] ?? 0;
    const now = mins[i] ?? 0;
    if (now === before) return 'Two rules start at the same amount.';
    if (now < before) return 'Put the rules in order, from the smallest amount to the largest.';
  }
  return null;
}

/** The rows as the API takes them. */
export function payloadFrom(rows: RuleRow[]) {
  return rows.map((r) => ({
    min_amount: r.min.trim(),
    required: r.who === 'chosen' && r.all ? 1 : r.count,
    require_all: r.who === 'chosen' && r.all,
    approver_ids: r.who === 'chosen' ? r.people : [],
  }));
}
