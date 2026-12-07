import { describe, expect, it } from 'vitest';

import type { LoginResult, TwoFactorChallenge } from './models';
import {
  backupCodesText,
  cleanBackupCode,
  cleanCode,
  isChallenge,
  isCompleteCode,
} from './two-factor';

const challenge: TwoFactorChallenge = {
  two_factor_required: true,
  challenge_token: 'abc',
  expires_at: '2026-01-01T00:00:00Z',
  setup_required: false,
};

const session: LoginResult = {
  token_type: 'Bearer',
  access_token: 'a',
  access_token_expires_at: '2026-01-01T00:00:00Z',
  refresh_token: 'r',
  refresh_token_expires_at: '2026-02-01T00:00:00Z',
  active_organization_id: null,
  organizations: [],
};

describe('isChallenge', () => {
  it('tells a challenge from a session', () => {
    expect(isChallenge(challenge)).toBe(true);
    expect(isChallenge(session)).toBe(false);
  });
});

describe('cleanCode', () => {
  it('keeps the digits an app shows with a space, and stops at six', () => {
    expect(cleanCode('123 456')).toBe('123456');
    expect(cleanCode('12-34-56-78')).toBe('123456');
    expect(cleanCode('ab12')).toBe('12');
  });

  it('is complete only with six digits', () => {
    expect(isCompleteCode('123456')).toBe(true);
    expect(isCompleteCode('12345')).toBe(false);
  });
});

describe('cleanBackupCode', () => {
  it('upper-cases and drops spaces', () => {
    expect(cleanBackupCode(' a1b2c-3d4e5 ')).toBe('A1B2C-3D4E5');
  });
});

describe('backupCodesText', () => {
  it('lists one code per line', () => {
    const text = backupCodesText(['AAAAA-11111', 'BBBBB-22222']);
    expect(text.split('\n')).toContain('AAAAA-11111');
    expect(text.split('\n')).toContain('BBBBB-22222');
  });
});
