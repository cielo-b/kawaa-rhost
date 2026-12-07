/**
 * The colour of a role's pill. A role keeps its colour wherever it is shown, because it comes from
 * the role's name and not from its place in a list; the Director is always the dark one, since that
 * is the role whose holder cannot be changed by others.
 *
 * Whole class names, not built from parts: Tailwind only generates the classes it can read.
 */
const PALETTE = [
  'bg-role-1 text-role-1-ink',
  'bg-role-2 text-role-2-ink',
  'bg-role-3 text-role-3-ink',
  'bg-role-4 text-role-4-ink',
  'bg-role-5 text-role-5-ink',
  'bg-role-6 text-role-6-ink',
] as const;

const DIRECTOR = 'bg-brand-dark text-white';

export function roleColor(label: string): string {
  if (label.trim().toLowerCase() === 'director') return DIRECTOR;
  let hash = 0;
  for (const ch of label.trim().toLowerCase()) hash = (hash * 31 + ch.charCodeAt(0)) >>> 0;
  return PALETTE[hash % PALETTE.length] ?? PALETTE[0];
}
