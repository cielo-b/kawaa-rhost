/**
 * Registering a farmer without registering them twice.
 *
 * A farmer recorded twice is not a tidiness problem: deliveries, payments and
 * the second payment all hang off the farmer id, so a duplicate splits one
 * person's harvest across two records and pays them wrongly. The API therefore
 * offers a check before the save, and refuses outright where a national ID
 * already exists — the one signal that is proof rather than a resemblance.
 *
 * This file holds the judgement that goes with that: which candidates are a
 * hard stop, and how to put a resemblance into words a registrar can act on.
 */
import { DUPLICATE_REASONS, labelFor, type DuplicateCandidate } from './models';

/**
 * A national ID match is the one the API will not let past, however the
 * registrar answers: two people do not share one. Everything else is a
 * resemblance for a human to judge.
 */
export function isHardDuplicate(candidate: DuplicateCandidate): boolean {
  return candidate.reasons.includes('same_national_id');
}

/** Whether anything found makes registering impossible rather than doubtful. */
export function blocksRegistration(candidates: DuplicateCandidate[]): boolean {
  return candidates.some(isHardDuplicate);
}

/**
 * Why this person looks like a duplicate, in words. Reasons come as codes and
 * several can apply at once, so they read as a list.
 */
export function describeReasons(candidate: DuplicateCandidate): string {
  return candidate.reasons.map((r) => labelFor(DUPLICATE_REASONS, r)).join(' · ');
}

/**
 * The name similarity as a percentage, for the registrar to weigh.
 *
 * The API scores 0..1. It is shown only as a rough figure because it is a
 * string comparison, not an identity: 90% is worth a second look, not a
 * conclusion.
 */
export function similarityPercent(candidate: DuplicateCandidate): number {
  return Math.round(candidate.similarity * 100);
}

/**
 * Whether a plot is worth sending at all.
 *
 * The farm endpoint needs a name and nothing else, so a plot is created only
 * when one is given — a tree count typed with no plot name is an unfinished
 * thought, not a plot, and the API would refuse it.
 */
export function hasPlot(plotName: string): boolean {
  return plotName.trim() !== '';
}

/**
 * What the EUDR rules still want for a plot, in words.
 *
 * The API computes this and does not enforce it: a plot can be saved
 * incomplete, because a registrar standing in a field may not have the
 * boundary yet. Saying what is outstanding is how it gets finished later.
 */
export function eudrNote(status: string): string | null {
  if (status === 'location_required') {
    return 'This plot still needs its coordinates for EUDR.';
  }
  if (status === 'polygon_required') {
    return 'Plots of 4 hectares or more need a mapped boundary for EUDR.';
  }
  return null;
}

/** The fewest characters worth searching farmers for. */
export const MIN_SEARCH = 3;

/**
 * What to ask the API to search for: the typed text without its surrounding
 * spaces, or nothing while it is too short. One or two letters match most of a
 * cooperative, and the name index cannot help with them.
 */
export function searchTerm(typed: string): string {
  const term = typed.trim();
  return [...term].length >= MIN_SEARCH ? term : '';
}

/** Whether something has been typed that is not yet long enough to search for. */
export function isTooShort(typed: string): boolean {
  return typed.trim() !== '' && searchTerm(typed) === '';
}
