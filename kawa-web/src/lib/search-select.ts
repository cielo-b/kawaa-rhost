/**
 * Matching for a select that can be searched.
 *
 * A person types part of a name and expects to see it, whatever capitals or accents they use and
 * whatever order the words are in, so "mukamana alph" finds "Alphonsine Mukamana".
 */

export interface SearchOption {
  value: string;
  label: string;
  /** A second line of text that is searched too, such as a code or a phone number. */
  hint?: string;
}

export interface SearchGroup {
  label: string;
  options: SearchOption[];
}

/** One option in the flat order it is listed in, with the heading it sits under. */
export interface Row {
  option: SearchOption;
  group: string | null;
}

/** Lower case, without accents, so "Éric" and "eric" are the same thing. */
export function fold(text: string): string {
  return text.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase();
}

/** Every option in the order shown: the ungrouped ones, then each group's. */
export function flatten(options: SearchOption[], groups: SearchGroup[]): Row[] {
  return [
    ...options.map((option) => ({ option, group: null })),
    ...groups.flatMap((g) => g.options.map((option) => ({ option, group: g.label }))),
  ];
}

/** The rows that match: every word typed appears somewhere in the label or the hint. */
export function matching(rows: Row[], query: string): Row[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  if (words.length === 0) return rows;
  return rows.filter(({ option }) => {
    const text = fold(`${option.label} ${option.hint ?? ''}`);
    return words.every((w) => text.includes(w));
  });
}

/** The label to show for the chosen value, or the placeholder when nothing is chosen. */
export function labelOf(rows: Row[], value: string, placeholder = ''): string {
  return (
    rows.find((r) => r.option.value === value)?.option.label ?? (value === '' ? placeholder : '')
  );
}
