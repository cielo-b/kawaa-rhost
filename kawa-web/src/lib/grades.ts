/**
 * A starting point for a new grade, so the form opens filled in.
 *
 * Grades are conventionally lettered A, B, C within a coffee form — the
 * cooperative's own quality bands — and the sort order decides what leads the
 * price board. Both are tedious to work out by hand and easy to suggest, so
 * the form opens with the next letter and an order that puts the new grade
 * last.
 *
 * Everything here is a suggestion: a cooperative using numbers, or names like
 * "FAQ", changes the field and nothing objects.
 */
import { COFFEE_FORMS, type CoffeeForm, type Grade } from './models';

export interface GradeSuggestion {
  code: string;
  sortOrder: number;
}

const LETTERS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';

/**
 * The next grade for one coffee form.
 *
 * The letter is suggested only when the form's existing grades are all single
 * letters: guessing the next code for a cooperative that writes "SCREEN-15"
 * would be worse than leaving the field empty for them to fill.
 */
export function suggestGrade(existing: Grade[], coffeeForm: CoffeeForm): GradeSuggestion {
  const inForm = existing.filter((g) => g.coffee_form === coffeeForm);

  // Order the new grade last, in steps of ten, so a grade can later be slipped
  // between two others without renumbering the rest.
  const highest = inForm.reduce((max, g) => Math.max(max, g.sort_order), -10);
  const sortOrder = Math.min(highest + 10, 1000);

  const codes = inForm.map((g) => g.code.trim().toUpperCase());
  const allSingleLetters = codes.length > 0 && codes.every((c) => /^[A-Z]$/.test(c));
  if (!allSingleLetters) {
    // No grades yet: A is the obvious first. A scheme we do not recognise: say
    // nothing.
    return { code: codes.length === 0 ? 'A' : '', sortOrder };
  }

  const used = new Set(codes);
  const next = [...LETTERS].find((l) => !used.has(l));
  return { code: next ?? '', sortOrder };
}

/** How a grade's name usually reads from its code, as a suggestion. */
export function suggestGradeName(code: string): string {
  const trimmed = code.trim().toUpperCase();
  return /^[A-Z]$/.test(trimmed) ? `Grade ${trimmed}` : '';
}

/**
 * A coffee type's code, derived from its name.
 *
 * The API needs both a code and a name, but the code is almost always the name
 * in capitals — so the form asks for the name and fills this in, rather than
 * making someone type "Arabica" twice. Anything that is not a letter or digit
 * becomes an underscore, because the code is what reports and exports key on.
 */
export function suggestTypeCode(name: string): string {
  return name
    .trim()
    .toUpperCase()
    .replace(/[^A-Z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 32);
}

/**
 * The stages a cooperative keeps grades for. With its own dry mill it sorts green coffee by screen,
 * registered at the mill, so it keeps no green grades.
 */
export const gradedForms = (hasDryMill: boolean) =>
  COFFEE_FORMS.filter((f) => !(hasDryMill && f.value === 'green'));
