import type { LoginResult, TwoFactorChallenge } from './models';

/** What the second step of signing in sends: a code from the app, or a backup code. */
export type SecondFactor = { code: string } | { backup_code: string };

/** Whether POST /auth/login answered with a challenge rather than a session. */
export function isChallenge(
  result: LoginResult | TwoFactorChallenge,
): result is TwoFactorChallenge {
  return 'two_factor_required' in result && result.two_factor_required === true;
}

/**
 * Makes the six digits from an authenticator app out of what was typed or
 * pasted. Apps show them as "123 456", and a paste brings the space with it.
 */
export function cleanCode(typed: string): string {
  return typed.replace(/\D/g, '').slice(0, 6);
}

/** Whether a TOTP code is complete enough to send. */
export function isCompleteCode(code: string): boolean {
  return /^\d{6}$/.test(code);
}

/** Backup codes read "A1B2C-3D4E5"; people type them in lower case and with spaces. */
export function cleanBackupCode(typed: string): string {
  return typed.replace(/\s/g, '').toUpperCase();
}

/**
 * Splits the backup codes into the text of a download, one per line, so they
 * can be saved somewhere other than the screen they are shown on once.
 */
export function backupCodesText(codes: string[]): string {
  return ['Kawaa backup codes', 'Each one signs you in once.', '', ...codes, ''].join('\n');
}
