/**
 * When a person has been inactive too long.
 *
 * The decision is pure: it takes the clock and the time of the last activity, so a test describes
 * a situation rather than waiting through it. Activity is shared between tabs through localStorage,
 * so working in one tab keeps the others from signing out.
 */
export const ACTIVITY_KEY = 'kawaa.activity';
export const NOTICE_KEY = 'kawaa.notice';

/** How long before the end the person is warned, in milliseconds. */
export const WARN_MS = 60_000;

export type IdleState =
  | { kind: 'off' }
  | { kind: 'active' }
  /** About to be signed out, with how many seconds are left. */
  | { kind: 'warning'; secondsLeft: number }
  | { kind: 'expired' };

/** `timeoutMinutes` of 0 means there is no timeout. */
export function idleState(now: number, lastActivity: number, timeoutMinutes: number): IdleState {
  if (timeoutMinutes <= 0) return { kind: 'off' };
  const left = lastActivity + timeoutMinutes * 60_000 - now;
  if (left <= 0) return { kind: 'expired' };
  if (left <= WARN_MS) return { kind: 'warning', secondsLeft: Math.ceil(left / 1000) };
  return { kind: 'active' };
}

/** The last activity any tab recorded, or `fallback` when none has. */
export function readActivity(fallback: number): number {
  try {
    const stored = Number(localStorage.getItem(ACTIVITY_KEY));
    return Number.isFinite(stored) && stored > 0 ? Math.max(stored, fallback) : fallback;
  } catch {
    return fallback;
  }
}

export function writeActivity(at: number): void {
  try {
    localStorage.setItem(ACTIVITY_KEY, String(at));
  } catch {
    // Blocked storage: this tab still tracks its own activity.
  }
}
