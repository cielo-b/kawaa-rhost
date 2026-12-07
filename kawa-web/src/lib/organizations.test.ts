import { describe, expect, it } from 'vitest';

import type { Organization, OrganizationActivity } from './models';
import { daysAgo, filterOrganizations, NO_FILTER, usageOf } from './organizations';

const org = (name: string, patch: Partial<Organization> = {}) =>
  ({
    name,
    code: name.toUpperCase(),
    type: 'cooperative',
    status: 'active',
    has_dry_mill: false,
    district: null,
    sector: null,
    cell: null,
    contact_name: null,
    contact_phone: null,
    contact_email: null,
    ...patch,
  }) as Organization;

const list = [
  org('Abakunda', { has_dry_mill: true, district: 'Musanze' }),
  org('Dukunde', { status: 'suspended' }),
  org('Naeb', { type: 'regulator' }),
];
const names = (patch: Partial<typeof NO_FILTER>) =>
  filterOrganizations(list, { ...NO_FILTER, ...patch }).map((o) => o.name);

describe('filterOrganizations', () => {
  it('keeps everything when nothing is chosen', () => {
    expect(names({})).toEqual(['Abakunda', 'Dukunde', 'Naeb']);
  });

  it('finds by name or place, whatever the case', () => {
    expect(names({ search: ' musan ' })).toEqual(['Abakunda']);
    expect(names({ search: 'DUKU' })).toEqual(['Dukunde']);
  });

  it('counts only cooperatives as with or without a dry mill', () => {
    expect(names({ dryMill: 'yes' })).toEqual(['Abakunda']);
    expect(names({ dryMill: 'no' })).toEqual(['Dukunde']);
  });

  it('applies every choice together', () => {
    expect(names({ type: 'cooperative', status: 'suspended' })).toEqual(['Dukunde']);
    expect(names({ type: 'regulator', dryMill: 'yes' })).toEqual([]);
  });
});

const NOW = new Date(2026, 11, 2, 12);
const lastUsed = (daysBefore: number | null) =>
  ({
    last_active_at:
      daysBefore === null ? null : new Date(NOW.getTime() - daysBefore * 86_400_000).toISOString(),
  }) as OrganizationActivity;

describe('usage', () => {
  it('goes from in use to quiet to not used lately', () => {
    expect(usageOf(lastUsed(0), NOW)).toBe('in_use');
    expect(usageOf(lastUsed(7), NOW)).toBe('in_use');
    expect(usageOf(lastUsed(8), NOW)).toBe('quiet');
    expect(usageOf(lastUsed(31), NOW)).toBe('idle');
    expect(usageOf(lastUsed(null), NOW)).toBe('never');
  });

  it('counts days by the calendar, not by 24 hours', () => {
    expect(daysAgo(new Date(2026, 11, 2, 0, 5).toISOString(), NOW)).toBe('Today');
    expect(daysAgo(new Date(2026, 11, 1, 23, 55).toISOString(), NOW)).toBe('Yesterday');
    expect(daysAgo(new Date(2026, 10, 20).toISOString(), NOW)).toBe('12 days ago');
  });
});
