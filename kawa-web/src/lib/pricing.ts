/**
 * Reading the price board, and grouping price history.
 *
 * The API sends the board as three flat lists — sites, grades and the cells in
 * force — rather than a nested grid, because a cell exists only where a price
 * has been approved. Turning that into the grid the screen draws is this
 * file's job, and keeping it here means the page renders and does not compute.
 *
 * The rule the whole feature rests on: **a delivery with no approved price is
 * blocked, never priced at a default** (see the backend's `no_approved_price`).
 * So an empty cell is not a cosmetic gap — it is a site where no coffee of that
 * grade can be bought — and `missingCells` is what the screens warn with.
 */
import { isFarmerBought } from './models';
import type { BoardCell, BoardGrade, PaymentTerms, Price, PriceBoard } from './models';

/** One cell's address: a site, a grade and when the farmer is paid. */
function cellKey(facilityId: string, gradeId: string, terms: PaymentTerms): string {
  return `${facilityId}\u0000${gradeId}\u0000${terms}`;
}

/**
 * The board as something a grid can read: `at(site, grade, terms)` answers with
 * the price in force there, or null where none has been approved.
 *
 * Built once per render of the board rather than searched per cell, which turns
 * drawing an n×m grid from n×m×cells into n×m.
 */
export interface BoardIndex {
  at: (facilityId: string, gradeId: string, terms?: PaymentTerms) => BoardCell | null;
  /** Whether any deferred price exists, so the column is only shown if used. */
  hasDeferred: boolean;
}

export function indexBoard(board: PriceBoard): BoardIndex {
  const cells = new Map<string, BoardCell>();
  let hasDeferred = false;
  for (const cell of board.prices) {
    // `payment_terms` is the contract's enum, so this narrows rather than casts.
    const terms: PaymentTerms = cell.payment_terms;
    if (terms === 'deferred') hasDeferred = true;
    cells.set(cellKey(cell.facility_id, cell.grade_id, terms), cell);
  }
  return {
    at: (facilityId, gradeId, terms = 'paid_now') =>
      cells.get(cellKey(facilityId, gradeId, terms)) ?? null,
    hasDeferred,
  };
}

/**
 * The grades a buying season can actually price.
 *
 * The API's board carries every active grade in the organization, including the
 * dry mill's green-coffee grades — but a season's sites are collection sites,
 * and green coffee is hulled at the mill rather than bought from a farmer. So
 * a green grade belongs on the catalog screen, not in a price grid, and
 * counting it as unpriced would raise an alarm about coffee nobody buys.
 *
 * This is why the dashboard's gap count can be lower than the board's own
 * `missing_prices`, which counts every site against every grade.
 */
export function priceableGrades(board: PriceBoard): BoardGrade[] {
  return board.grades.filter((g) => isFarmerBought(g.coffee_form));
}

/** The grades the board carries that a season does not price, for explaining it. */
export function unpricedGrades(board: PriceBoard): BoardGrade[] {
  return board.grades.filter((g) => !isFarmerBought(g.coffee_form));
}

/** A site and grade with no paid-now price: coffee that cannot be bought there. */
export interface MissingCell {
  facilityId: string;
  facilityName: string;
  gradeId: string;
  gradeCode: string;
  /** The grade's real name, which is what a warning should say. */
  gradeName: string;
}

/**
 * Every site × grade pair with no paid-now price in force.
 *
 * This names them, which is what a user needs in order to fix it, and it counts
 * fewer than the board's own `missing_prices` on purpose: only open sites, and
 * only grades a season prices. A site that has not opened yet, or has closed,
 * is not buying coffee, and a dry-mill grade is never bought at all — so
 * neither is a gap that blocks anything.
 */
export function missingCells(board: PriceBoard): MissingCell[] {
  const index = indexBoard(board);
  const gaps: MissingCell[] = [];
  for (const site of board.sites) {
    if (site.site_status !== 'open') continue;
    for (const grade of priceableGrades(board)) {
      if (index.at(site.facility_id, grade.id)) continue;
      gaps.push({
        facilityId: site.facility_id,
        facilityName: site.facility_name,
        gradeId: grade.id,
        gradeCode: grade.code,
        gradeName: grade.name,
      });
    }
  }
  return gaps;
}

/**
 * The price history of one site and grade, newest version first.
 *
 * `GET /sessions/{id}/prices` is every version of every price, which is the
 * audit trail: a delivery keeps the version it was priced at, so an old row is
 * not clutter. Grouping it is how a screen shows "what this grade cost here,
 * and what it costs now".
 */
export interface PriceSeries {
  facilityId: string;
  facilityCode: string;
  gradeId: string;
  gradeCode: string;
  terms: PaymentTerms;
  /** Newest version first. */
  versions: Price[];
}

export function groupHistory(prices: Price[]): PriceSeries[] {
  const groups = new Map<string, PriceSeries>();
  for (const price of prices) {
    const key = cellKey(price.facility_id, price.grade_id, price.payment_terms);
    let series = groups.get(key);
    if (!series) {
      series = {
        facilityId: price.facility_id,
        facilityCode: price.facility_code,
        gradeId: price.grade_id,
        gradeCode: price.grade_code,
        terms: price.payment_terms,
        versions: [],
      };
      groups.set(key, series);
    }
    series.versions.push(price);
  }
  for (const series of groups.values()) {
    series.versions.sort((a, b) => b.version - a.version);
  }
  return [...groups.values()].sort(
    (a, b) =>
      a.facilityCode.localeCompare(b.facilityCode) ||
      a.gradeCode.localeCompare(b.gradeCode) ||
      a.terms.localeCompare(b.terms),
  );
}

/** The tone for a price's approval pill. */
export function approvalTone(status: Price['status']): 'ok' | 'warn' | 'danger' | 'info' {
  if (status === 'approved') return 'ok';
  if (status === 'pending_approval') return 'warn';
  if (status === 'rejected') return 'danger';
  return 'info';
}

/**
 * Prices this user may decide on, split by what they may do.
 *
 * Four-eyes: the API refuses an approval by the proposer, so a user's own
 * proposals are offered for withdrawal instead of approval even when they hold
 * `pricing.approve`. `created_by` is the user id the API recorded, which is why
 * this takes the caller's own id rather than reading a session.
 */
export interface PendingSplit {
  /** Someone else's proposals, which this user may approve or reject. */
  toDecide: Price[];
  /** This user's own proposals, which they may only withdraw. */
  own: Price[];
}

export function splitPending(prices: Price[], userId: string | null): PendingSplit {
  const pending = prices.filter((p) => p.status === 'pending_approval');
  return {
    toDecide: pending.filter((p) => p.created_by !== userId),
    own: pending.filter((p) => p.created_by === userId),
  };
}

/**
 * Whether a price this user proposes takes effect at once.
 *
 * Both halves have to hold. The organization must have had the four-eyes rule
 * turned off by a platform administrator, *and* the user must already hold
 * `pricing.approve` — the setting shortcuts the second pair of eyes, it never
 * grants the power, so someone with `pricing.create` alone still waits for an
 * approver. The API decides this the same way; this is so a screen can say
 * which will happen before anything is typed.
 *
 * Note it is not the whole answer: a price below the regulator's floor waits
 * however this comes out, which only the server can know, so a screen says
 * "these take effect" and names that exception rather than promising.
 */
export function approvesOnSave(
  organization: { price_approvals_required: number } | null,
  holdsApprove: boolean,
): boolean {
  return organization !== null && organization.price_approvals_required === 0 && holdsApprove;
}

/** What the organization's approval rule means, in a sentence, for a screen that sets or decides prices. */
export function approvalsLine(required: number): string {
  if (required === 0)
    return 'Prices take effect as soon as they are saved, by whoever may approve them.';
  if (required === 1) return 'A price takes effect when one other person approves it.';
  return `A price takes effect when ${required} other people have approved it.`;
}
