import { describe, expect, it } from 'vitest';

import { roleColor } from './role-colors';

describe('roleColor', () => {
  it('gives a role the same colour every time, whatever the case', () => {
    expect(roleColor('Accountant')).toBe(roleColor('accountant '));
  });

  it('keeps the Director apart from every other role', () => {
    for (const name of ['Accountant', 'Manager', 'Field agent', 'Cashier', 'Auditor']) {
      expect(roleColor(name)).not.toBe(roleColor('Director'));
    }
  });

  it('spreads different roles over more than one colour', () => {
    const names = ['Accountant', 'Manager', 'Field agent', 'Cashier', 'Auditor', 'Clerk', 'Driver'];
    expect(new Set(names.map(roleColor)).size).toBeGreaterThan(2);
  });
});
