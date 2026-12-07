/**
 * Per-person exceptions to what a role gives.
 *
 * A role is a bundle of permissions. An override is one person's exception to it: `allow` holds a
 * permission whether or not a role gives it, `deny` removes it even where a role does, and
 * `inherit` (no override at all) follows the roles. The API stores only allow and deny.
 */
import type { PermissionOverride } from './models';

export type Choice = 'inherit' | 'allow' | 'deny';

/** What each permission is set to, by code. A code that is absent is `inherit`. */
export type Choices = Record<string, Choice>;

export function choicesOf(overrides: PermissionOverride[]): Choices {
  return Object.fromEntries(overrides.map((o) => [o.permission_code, o.effect]));
}

/** The request body: inherit is the absence of a row, so it is left out. */
export function toOverrides(choices: Choices): PermissionOverride[] {
  return Object.entries(choices)
    .filter((entry): entry is [string, 'allow' | 'deny'] => entry[1] !== 'inherit')
    .map(([permission_code, effect]) => ({ permission_code, effect }))
    .sort((a, b) => a.permission_code.localeCompare(b.permission_code));
}

/** Whether they would hold the permission after saving. */
export function effective(choice: Choice, inherited: boolean): boolean {
  return choice === 'allow' || (choice === 'inherit' && inherited);
}

/** Whether two sets of choices mean the same thing. */
export function sameChoices(a: Choices, b: Choices): boolean {
  return JSON.stringify(toOverrides(a)) === JSON.stringify(toOverrides(b));
}

/**
 * The override that makes someone hold (or not hold) a permission, given whether their roles do:
 * the same as the roles means no override; otherwise allow what a role does not give, or deny what
 * it does.
 */
export function choiceFor(wanted: boolean, inherited: boolean): Choice {
  if (wanted === inherited) return 'inherit';
  return wanted ? 'allow' : 'deny';
}

/** The action a permission allows: the last part of its code, `approve` in `payment.approve`. */
export function verbOf(code: string): string {
  return code.slice(code.lastIndexOf('.') + 1);
}

/** The actions that appear in a list of codes, commonest first, each with how many permissions. */
export function verbCounts(codes: string[]): { verb: string; count: number }[] {
  const counts = new Map<string, number>();
  for (const code of codes) counts.set(verbOf(code), (counts.get(verbOf(code)) ?? 0) + 1);
  return [...counts.entries()]
    .map(([verb, count]) => ({ verb, count }))
    .sort((a, b) => b.count - a.count || a.verb.localeCompare(b.verb));
}
