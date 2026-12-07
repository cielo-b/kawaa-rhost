import { describe, expect, it } from 'vitest';

import type { Role } from './models';
import { offeredAt, rolesAt, rolesGivenBy, worksAt } from './role-levels';

const role = (code: string, needsMill = false) => ({ code, needs_dry_mill: needsMill }) as Role;

describe('role levels', () => {
  it('offers each level its own roles', () => {
    const roles = [
      role('organization_admin'),
      role('washing_station_staff'),
      role('collection_site_manager'),
      role('dry_mill_storekeeper', true),
    ];
    expect(rolesAt(roles, 'collection_site').map((r) => r.code)).toEqual([
      'collection_site_manager',
    ]);
    expect(rolesAt(roles, 'washing_station').map((r) => r.code)).toEqual([
      'washing_station_staff',
      'collection_site_manager',
    ]);
    expect(rolesAt(roles, 'dry_mill').map((r) => r.code)).toEqual(['dry_mill_storekeeper']);
    expect(rolesAt(roles, undefined)).toHaveLength(4);
  });

  it('offers the branch director at a washing station only', () => {
    expect(offeredAt(role('branch_director'), 'washing_station')).toBe(true);
    expect(offeredAt(role('branch_director'), 'organization')).toBe(false);
  });

  it('offers the branch admin at a washing station only', () => {
    expect(offeredAt(role('branch_admin'), 'washing_station')).toBe(true);
    expect(offeredAt(role('branch_admin'), 'organization')).toBe(false);
    expect(worksAt('member.manage', 'washing_station')).toBe(true);
  });

  it('leaves a station manager only the station jobs to give', () => {
    const roles = [
      { ...role('washing_station_staff'), station_delegable: true },
      { ...role('branch_admin'), station_delegable: false },
    ];
    expect(rolesGivenBy(roles, false).map((r) => r.code)).toEqual(['washing_station_staff']);
    expect(rolesGivenBy(roles, true)).toHaveLength(2);
  });

  it('offers a role the organization made everywhere but the dry mill', () => {
    expect(offeredAt(role('hr'), 'washing_station')).toBe(true);
    expect(offeredAt(role('hr'), 'dry_mill')).toBe(false);
  });

  it('says which permissions do nothing below the whole organization', () => {
    expect(worksAt('ledger.view', 'washing_station')).toBe(false);
    expect(worksAt('ledger.view', 'organization')).toBe(true);
    expect(worksAt('stock.read', 'washing_station')).toBe(true);
  });
});
