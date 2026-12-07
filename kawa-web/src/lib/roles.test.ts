import { describe, expect, it } from 'vitest';

import type { Permission, Role } from './models';
import {
  directorRoleCodes,
  grantableRoles,
  groupByModule,
  isDirector,
  mayChangeDirector,
  roleMatches,
  whyNotAssignable,
} from './roles';

const catalogue: Permission[] = [
  { code: 'collection.create', module: 'collection', description: 'Record coffee deliveries' },
  { code: 'collection.verify', module: 'collection', description: 'Verify deliveries' },
  { code: 'payment.approve', module: 'finance', description: 'Approve payment batches' },
  { code: 'audit.read', module: 'audit', description: 'View the audit log' },
];

const role = (over: Partial<Role>): Role =>
  ({
    id: 'r1',
    code: 'storekeeper',
    name: 'Storekeeper',
    description: '',
    system: true,
    assignable: true,
    permissions: [],
    ...over,
  }) as Role;

describe('groupByModule', () => {
  it('groups permissions by module and describes each one', () => {
    const groups = groupByModule(['payment.approve', 'collection.create'], catalogue, () => false);
    expect(groups).toEqual([
      {
        module: 'collection',
        permissions: [
          { code: 'collection.create', description: 'Record coffee deliveries', held: false },
        ],
      },
      {
        module: 'finance',
        permissions: [
          { code: 'payment.approve', description: 'Approve payment batches', held: false },
        ],
      },
    ]);
  });

  it('marks the ones the reader holds themselves', () => {
    const groups = groupByModule(
      ['collection.create'],
      catalogue,
      (c) => c === 'collection.create',
    );
    expect(groups[0]!.permissions[0]!.held).toBe(true);
  });

  it('shows a permission the catalogue cannot explain rather than dropping it', () => {
    // A role granting something nobody can describe is the thing a reader of
    // this screen most needs to see.
    const groups = groupByModule(['collection.create', 'mystery.power'], catalogue, () => false);
    const other = groups.find((g) => g.module === 'other');
    expect(other?.permissions).toEqual([
      { code: 'mystery.power', description: 'mystery.power', held: false },
    ]);
  });

  it('puts the unexplained group last', () => {
    const groups = groupByModule(['mystery.power', 'audit.read'], catalogue, () => false);
    expect(groups.map((g) => g.module)).toEqual(['audit', 'other']);
  });

  it('is stable and drops duplicates', () => {
    const groups = groupByModule(
      ['collection.verify', 'collection.create', 'collection.create'],
      catalogue,
      () => false,
    );
    expect(groups[0]!.permissions.map((p) => p.code)).toEqual([
      'collection.create',
      'collection.verify',
    ]);
  });

  it('handles a role with no permissions', () => {
    expect(groupByModule([], catalogue, () => false)).toEqual([]);
  });
});

describe('roleMatches', () => {
  const storekeeper = role({ permissions: ['collection.create'] });

  it('searches the name and the code', () => {
    expect(roleMatches(storekeeper, catalogue, 'store')).toBe(true);
    expect(roleMatches(storekeeper, catalogue, 'storekeeper')).toBe(true);
  });

  it('searches what the permissions actually say', () => {
    // Someone hunting for "who can record deliveries" types the words, not
    // the permission code.
    expect(roleMatches(storekeeper, catalogue, 'deliveries')).toBe(true);
    expect(roleMatches(storekeeper, catalogue, 'collection.create')).toBe(true);
  });

  it('does not match what is absent', () => {
    expect(roleMatches(storekeeper, catalogue, 'payment')).toBe(false);
  });
});

describe('whyNotAssignable', () => {
  it('says nothing for a role that can be granted', () => {
    expect(whyNotAssignable(role({ assignable: true }))).toBeNull();
  });

  it('explains that a profile grants it instead', () => {
    expect(whyNotAssignable(role({ code: 'field_agent', assignable: false }))).toContain(
      'agent code',
    );
    expect(whyNotAssignable(role({ code: 'transporter', assignable: false }))).toContain(
      'transporter profile',
    );
  });

  it('explains that another role supersedes it', () => {
    expect(whyNotAssignable(role({ code: 'cooperative_admin', assignable: false }))).toContain(
      'also in another role',
    );
  });
});

describe('roles and Directors', () => {
  const roles = [
    role({ code: 'organization_admin', permissions: ['organization.manage', 'member.manage'] }),
    role({ code: 'cooperative_admin', permissions: ['member.manage', 'farmer.read'] }),
    role({ code: 'finance_officer', permissions: ['payment.create'] }),
    role({ code: 'field_agent', permissions: ['collection.create'], assignable: false }),
  ];

  it('knows which roles make a Director', () => {
    expect([...directorRoleCodes(roles)]).toEqual(['organization_admin']);
  });

  it('offers every role that can be given by hand, the Director role included', () => {
    expect(grantableRoles(roles).map((r) => r.code)).toEqual([
      'organization_admin',
      'cooperative_admin',
      'finance_officer',
    ]);
  });

  it('is a Director only with the organization permission across all of it', () => {
    expect(isDirector([{ code: 'organization.manage', all_facilities: true }])).toBe(true);
    expect(isDirector([{ code: 'organization.manage', all_facilities: false }])).toBe(false);
    expect(isDirector([{ code: 'member.manage', all_facilities: true }])).toBe(false);
    expect(isDirector(undefined)).toBe(false);
  });
});

describe('mayChangeDirector', () => {
  const grant = (code: string, all_facilities = true) => [{ code, all_facilities }];

  it('is true for a Director and for whoever may give any role', () => {
    expect(mayChangeDirector(grant('organization.manage'))).toBe(true);
    expect(mayChangeDirector(grant('member.grant_any_role'))).toBe(true);
  });

  it('is false for an ordinary member manager, or a grant limited to a site', () => {
    expect(mayChangeDirector(grant('member.manage'))).toBe(false);
    expect(mayChangeDirector(grant('member.grant_any_role', false))).toBe(false);
    expect(mayChangeDirector(undefined)).toBe(false);
  });
});
