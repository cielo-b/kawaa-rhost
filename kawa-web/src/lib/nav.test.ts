import { describe, expect, it } from 'vitest';

import type { AdminLevel } from './models';
import { type NavItem, type Permissions, isActive, navFor, roleSummary } from './nav';

/**
 * The menu is built from permissions, never role names, so these tests describe
 * users by what they hold. `Permissions` is all navFor reads, so there is no
 * need for a session or any HTTP.
 */
function sessionWith(
  permissions: string[],
  opts: { platformAdmin?: boolean; orgId?: string | null; adminLevel?: AdminLevel } = {},
): Permissions {
  const held = new Set(permissions);
  const can = (code: string) => held.has(code);
  const adminLevel: AdminLevel | null =
    opts.adminLevel ?? ((opts.platformAdmin ?? false) ? 'system' : null);
  return {
    can,
    canAny: (...codes: string[]) => codes.some(can),
    canOrgWide: can,
    adminLevel,
    inAdminMode: adminLevel !== null && opts.orgId === null,
  };
}

const labels = (session: Permissions) =>
  navFor(session).flatMap((g) => g.items.map((i) => i.label));

describe('navFor', () => {
  it('shows a cooperative administrator the people and sites they can open', () => {
    const session = sessionWith([
      'facility.read',
      'member.read',
      'agent.read',
      'transporter.read',
      'role.read',
    ]);
    expect(labels(session)).toEqual([
      'Users',
      'Agents',
      'Transporters',
      'Collection sites',
      'Washing stations',
      'Roles',
    ]);
  });

  it('shows washing-station staff only their places, not the people pages', () => {
    const session = sessionWith(['facility.read', 'dispatch.receive']);
    expect(labels(session)).toEqual(['At the station', 'Collection sites', 'Washing stations']);
  });

  it('shows Farmers to whoever may read them, under People', () => {
    expect(labels(sessionWith(['farmer.read']))).toEqual(['Farmers']);
    expect(navFor(sessionWith(['farmer.read']))[0]!.label).toBe('People');
    expect(labels(sessionWith(['member.read']))).not.toContain('Farmers');
  });

  it('shows Roles only to whoever may read roles', () => {
    expect(labels(sessionWith(['role.read']))).toEqual(['Roles']);
    expect(labels(sessionWith(['member.read']))).not.toContain('Roles');
  });

  it('shows Users to anyone who can read any kind of person', () => {
    // It needs just one of the three reads: the lists it cannot fetch simply
    // contribute nobody.
    expect(labels(sessionWith(['agent.read']))).toEqual(['Users', 'Agents']);
    // Users is the only people screen a member reader gets: the old Members
    // list is gone, since Users shows the same person plus their other profiles.
    expect(labels(sessionWith(['member.read']))).toEqual(['Users']);
  });

  it('shows an agent the seasons, which is all they need from the dashboard', () => {
    // The API lets collection.create read /sessions, because an agent has to
    // know which season their site is buying in. It gets them nothing else.
    expect(labels(sessionWith(['collection.create']))).toEqual(['Seasons']);
  });

  it('shows the buying menu to whoever may see prices', () => {
    expect(labels(sessionWith(['pricing.view']))).toEqual(['Seasons', 'Prices', 'Grades']);
    expect(labels(sessionWith(['pricing.view', 'farmer.read']))).toEqual([
      'Farmers',
      'Seasons',
      'Prices',
      'Grades',
    ]);
    // Setting prices without being able to see them is not a real state, but
    // the menu still has to be led by a read.
    expect(labels(sessionWith(['session.create']))).toEqual(['Seasons']);
  });

  it('shows the finance menu to whoever handles the money', () => {
    // A site manager counts the cash an agent is holding, so the balances are
    // theirs to see; paying statements out is the accountant's.
    expect(labels(sessionWith(['cash.count']))).toEqual(['Agent money']);
    expect(labels(sessionWith(['payment.create']))).toEqual([
      'Overview',
      'Farmer payments',
      'Agent money',
    ]);
    expect(labels(sessionWith(['cash.reimburse.approve']))).toEqual(['Overview', 'Agent money']);
    // Agent statements have no link of their own: they are reached from Agent money.
    expect(labels(sessionWith(['payment.create', 'payment.execute']))).not.toContain(
      'Agent statements',
    );
    // Reading an agent's profile is not handling their money.
    expect(labels(sessionWith(['agent.read']))).not.toContain('Agent money');
  });

  it('shows expenses to whoever records, approves or reads them, and the books only to those who may read them', () => {
    expect(labels(sessionWith(['expense.record']))).toEqual(['Expenses']);
    expect(labels(sessionWith(['expense.approve']))).toEqual(['Expenses']);
    expect(labels(sessionWith(['expense.view', 'ledger.view']))).toEqual([
      'Buyers',
      'Expenses',
      'Books',
      'Journal',
    ]);
    // Buyer advances are seen by whoever records buyers' payments, and not by everybody who sees expenses.
    expect(labels(sessionWith(['stock.payment.record']))).toEqual(['Sales', 'Buyers']);
    expect(labels(sessionWith(['expense.view']))).not.toContain('Buyers');
    // Setting the limit is the Director's, and sits with the other limits.
    expect(labels(sessionWith(['expense.manage']))).toEqual(['Limits & approvals']);
    // So are the rules for who approves, and how many.
    expect(labels(sessionWith(['approval.manage']))).toEqual(['Limits & approvals']);
  });

  it('shows the cash book to whoever records or reads it', () => {
    expect(labels(sessionWith(['cashbook.record']))).toEqual(['Cash book']);
    expect(labels(sessionWith(['cashbook.view']))).toEqual(['Cash book']);
  });

  it('shows the limits page only to whoever may change a limit', () => {
    expect(labels(sessionWith(['weight.tolerance.manage']))).toEqual(['Limits & approvals']);
    expect(labels(sessionWith(['stock.tolerance.manage']))).toEqual(['Limits & approvals']);
    expect(labels(sessionWith(['facility.read']))).not.toContain('Limits & approvals');
    // The three limits are one link, not three.
    expect(
      labels(sessionWith(['weight.tolerance.manage', 'stock.tolerance.manage', 'expense.manage'])),
    ).toEqual(['Limits & approvals']);
  });

  it('drops a group once nothing in it is permitted', () => {
    // Quality has no screens yet, so its permission earns no menu at all.
    const session = sessionWith(['quality.inspect']);
    expect(navFor(session)).toEqual([]);
  });

  it('shows the platform menu only to an administrator outside an organization', () => {
    expect(labels(sessionWith([], { platformAdmin: true, orgId: null }))).toEqual([
      'Admins',
      'Organizations',
      'Security',
      'System health',
      'Phone app',
    ]);
    // The same person working inside a cooperative manages that cooperative.
    expect(labels(sessionWith(['facility.read'], { platformAdmin: true, orgId: 'org1' }))).toEqual([
      'Collection sites',
      'Washing stations',
    ]);
  });
});

describe('roleSummary, the six named roles', () => {
  // The permission sets each seeded role actually holds, so the wording on
  // screen cannot drift from the role names in migration 000015.
  const ROLES: [string, string[]][] = [
    ['Agent', ['collection.create', 'farmer.create', 'dispatch.create', 'transport.handover']],
    [
      'Accountant',
      ['cash.count', 'cash.float.issue', 'payment.create', 'payment.execute', 'transport.pay'],
    ],
    ['Receptionist', ['dispatch.receive', 'facility.read']],
    ['Production', ['dispatch.receive', 'collection.verify', 'dispatch.create']],
    ['Storekeeper', ['facility.read', 'inventory.adjust', 'inventory.transfer']],
    ['Director', ['organization.manage', 'member.manage', 'facility.manage']],
  ];

  it.each(ROLES)('calls a %s what the role is called', (expected, permissions) => {
    expect(roleSummary(sessionWith(permissions))).toBe(expected);
  });

  it('calls somebody who may give any role, and runs nothing, the Org Admin', () => {
    const session = sessionWith(['member.manage', 'member.grant_any_role', 'role.manage']);
    expect(roleSummary(session)).toBe('Org Admin');
  });

  it('calls somebody who manages users at a station only a branch admin', () => {
    const session = sessionWith(['member.manage', 'member.read', 'role.read', 'facility.read']);
    expect(roleSummary({ ...session, canOrgWide: () => false })).toBe('Branch admin');
  });

  it('does not mistake a collection site manager for an accountant', () => {
    // A site manager holds cash.count too, so the accountant branch is keyed
    // on creating and executing payments instead.
    const siteManager = [
      'collection.create',
      'collection.verify',
      'cash.count',
      'session.close',
      'farmer.update',
    ];
    expect(roleSummary(sessionWith(siteManager))).toBe('Collection site manager');
  });

  it('does not mistake a cooperative administrator for production', () => {
    // They hold dispatch.receive and collection.verify as well.
    const coopAdmin = ['session.create', 'pricing.create', 'dispatch.receive', 'collection.verify'];
    expect(roleSummary(sessionWith(coopAdmin))).toBe('Cooperative administrator');
  });
});

describe('navFor, admin tiers', () => {
  it('shows a national administrator the organizations, but not Administrators', () => {
    // They onboard and support cooperatives; appointing admins is the system
    // tier's alone, so the menu must not offer it.
    const session = sessionWith([], { adminLevel: 'national', orgId: null });
    expect(labels(session)).toEqual(['Organizations', 'Security']);
  });

  it('shows Administrators only to the system tier', () => {
    expect(labels(sessionWith([], { platformAdmin: true, orgId: null }))).toEqual([
      'Admins',
      'Organizations',
      'Security',
      'System health',
      'Phone app',
    ]);
  });

  it('hides both from a cooperative administrator', () => {
    const session = sessionWith(['facility.read', 'member.read', 'organization.manage'], {
      orgId: 'org1',
    });
    expect(labels(session)).not.toContain('Admins');
    expect(labels(session)).not.toContain('Organizations');
  });

  it('hides Organizations from a system administrator working inside one', () => {
    // Switching into a cooperative makes them an ordinary member of it.
    const session = sessionWith(['facility.read'], { platformAdmin: true, orgId: 'org1' });
    expect(labels(session)).toEqual(['Collection sites', 'Washing stations']);
  });
});

describe('roleSummary', () => {
  it('names the user by what they can do, so custom roles still read sensibly', () => {
    expect(roleSummary(sessionWith([], { platformAdmin: true, orgId: null }))).toBe(
      'Platform administrator',
    );
    expect(roleSummary(sessionWith([], { adminLevel: 'national', orgId: null }))).toBe(
      'National administrator',
    );
    expect(roleSummary(sessionWith(['organization.manage']))).toBe('Director');
    expect(roleSummary(sessionWith(['session.create', 'pricing.create']))).toBe(
      'Cooperative administrator',
    );
    expect(roleSummary(sessionWith(['pricing.approve']))).toBe('Finance');
    expect(roleSummary(sessionWith(['expense.record', 'expense.view']))).toBe('Expense recorder');
    expect(roleSummary(sessionWith(['collection.create', 'collection.verify']))).toBe(
      'Collection site manager',
    );
    expect(roleSummary(sessionWith(['dispatch.receive']))).toBe('Receptionist');
    expect(roleSummary(sessionWith(['dispatch.receive', 'collection.verify']))).toBe('Production');
    expect(roleSummary(sessionWith(['facility.read']))).toBe('Member');
  });
});

describe('navFor daily workers', () => {
  it('shows the labour page to whoever can read it, and to nobody else', () => {
    expect(labels(sessionWith(['labour.read']))).toContain('Daily workers');
    expect(labels(sessionWith(['facility.read', 'dispatch.receive']))).not.toContain(
      'Daily workers',
    );
  });
});

describe('navFor stock', () => {
  it('shows stock to whoever can read it, and the limits only to whoever sets one', () => {
    expect(labels(sessionWith(['stock.read']))).toContain('Stock');
    expect(labels(sessionWith(['stock.read']))).not.toContain('Limits & approvals');
    expect(labels(sessionWith(['stock.tolerance.manage']))).toContain('Limits & approvals');
    expect(labels(sessionWith(['facility.read', 'dispatch.receive']))).not.toContain('Stock');
  });
});

describe('how the menu is arranged', () => {
  const everything = [
    'farmer.read',
    'pricing.view',
    'dispatch.receive',
    'stock.read',
    'labour.read',
    'payment.create',
    'cashbook.view',
    'expense.view',
    'stock.price.view',
    'ledger.view',
    'member.read',
    'agent.read',
    'transporter.read',
    'role.read',
    'facility.read',
    'weight.tolerance.manage',
    'audit.read',
  ];

  it('groups by the work, in the order people do it', () => {
    expect(navFor(sessionWith(everything)).map((g) => g.label)).toEqual([
      'Washing station',
      'Selling',
      'Finance',
      'Records',
      'People',
      'Settings',
    ]);
  });

  it('keeps seasons, prices and grades under Settings', () => {
    const settings = navFor(sessionWith(everything)).find((g) => g.label === 'Settings');
    expect(settings?.items.slice(0, 3).map((i) => i.label)).toEqual([
      'Seasons',
      'Prices',
      'Grades',
    ]);
  });

  it('gives no two links the same address, and no two in a group the same name', () => {
    const items = navFor(sessionWith([...everything, 'second_payment.approve'])).flatMap(
      (g) => g.items,
    );
    expect(new Set(items.map((i) => i.path)).size).toBe(items.length);
    expect(new Set(items.map((i) => i.label)).size).toBe(items.length);
  });

  it('keeps a short menu: a Director sees no more links than there are things to do', () => {
    const director = sessionWith([
      ...everything,
      'expense.manage',
      'stock.tolerance.manage',
      'cashbook.record',
      'payment.approve',
      'payment.execute',
      'second_payment.approve',
    ]);
    expect(labels(director).length).toBeLessThanOrEqual(24);
  });
});

describe('isActive', () => {
  const item = (over: Partial<NavItem>): NavItem => ({
    icon: 'leaf',
    path: '/sites',
    label: 'Collection sites',
    ...over,
  });

  it('lights an item on its own page and on the pages under it', () => {
    expect(isActive(item({}), '/sites')).toBe(true);
    expect(isActive(item({}), '/sites/new')).toBe(true);
    expect(isActive(item({}), '/sites-other')).toBe(false);
    expect(isActive(item({}), '/branches')).toBe(false);
  });

  it('lights Overview only on itself, not on every finance page', () => {
    const overview = item({ path: '/finance', exact: true });
    expect(isActive(overview, '/finance')).toBe(true);
    expect(isActive(overview, '/finance/books')).toBe(false);
  });

  it('keeps an item lit on the pages that belong to it', () => {
    const money = item({ path: '/finance/agent-cash', also: ['/finance/agent-settlements'] });
    expect(isActive(money, '/finance/agent-settlements')).toBe(true);
    const limits = item({
      path: '/limits',
      also: ['/weight-limit', '/stock-limit', '/expense-settings'],
    });
    expect(isActive(limits, '/stock-limit')).toBe(true);
    expect(isActive(limits, '/stock')).toBe(false);
  });
});

describe('a regulator', () => {
  const holding = (...codes: string[]) => ({
    can: (code: string) => codes.includes(code),
    canAny: (...wanted: string[]) => wanted.some((c) => codes.includes(c)),
    canOrgWide: (c: string) => codes.includes(c),
    inAdminMode: false,
    adminLevel: null,
    isRegulator: true,
  });

  it('is named by what its role holds, not as a cooperative role', () => {
    expect(roleSummary(holding('member.manage', 'oversight.view', 'audit.read'))).toBe(
      'Regulator administrator',
    );
    expect(roleSummary(holding('oversight.view', 'oversight.records'))).toBe('Regulator inspector');
    expect(roleSummary(holding('oversight.view'))).toBe('Regulator analyst');
  });

  it('sees the cooperatives only with the permission to view them', () => {
    const paths = (s: ReturnType<typeof holding>) =>
      navFor(s).flatMap((g) => g.items.map((i) => i.path));
    expect(paths(holding('oversight.view'))).toContain('/oversight');
    expect(paths(holding('member.read'))).not.toContain('/oversight');
  });
});

describe('the dry mill', () => {
  const keeper = (hasDryMill: boolean) => ({
    can: (code: string) => code.startsWith('drymill.'),
    canAny: (...codes: string[]) => codes.some((c) => c.startsWith('drymill.')),
    canOrgWide: (c: string) => c.startsWith('drymill.'),
    inAdminMode: false,
    adminLevel: null,
    hasDryMill,
  });

  it('comes first in the menu', () => {
    const groups = navFor({
      ...keeper(true),
      can: () => true,
      canAny: () => true,
      canOrgWide: () => true,
    }).map((g) => g.label);
    expect(groups.slice(0, 2)).toEqual(['Dry mill', 'Washing station']);
  });

  it('is in the menu only where the organization has one', () => {
    const paths = (has: boolean) => navFor(keeper(has)).flatMap((g) => g.items.map((i) => i.path));
    expect(paths(true)).toContain('/dry-mill');
    expect(paths(false)).not.toContain('/dry-mill');
    expect(roleSummary(keeper(true))).toBe('Dry mill storekeeper');
  });
});

describe('roleSummary for a branch director', () => {
  it('is told apart from the accountant', () => {
    const codes = ['stock.out.approve', 'labour.close', 'payment.create'];
    const can = (c: string) => codes.includes(c);
    expect(
      roleSummary({
        can,
        canAny: (...cs: string[]) => cs.some(can),
        canOrgWide: () => false,
        adminLevel: null,
        inAdminMode: false,
      }),
    ).toBe('Branch director');
  });
});

describe('navFor for somebody limited to some sites', () => {
  const SITES = [
    { id: 'ws', type: 'washing_station' as const },
    { id: 'mill', type: 'dry_mill' as const },
  ];
  /** Holds every one of these permissions, but only at the sites given. */
  const at = (codes: string[], ...ids: string[]): Permissions => {
    const can = (code: string, site?: string | null) =>
      codes.includes(code) && (!site || ids.includes(site));
    return {
      can,
      canAny: (...wanted: string[]) => wanted.some((c) => can(c)),
      canOrgWide: () => false,
      adminLevel: null,
      inAdminMode: false,
      hasDryMill: true,
    };
  };
  const shown = (session: Permissions) =>
    navFor(session, SITES).flatMap((g) => g.items.map((i) => i.label));

  const accountant = [
    'stock.read',
    'stock.payment.record',
    'drymill.read',
    'cashbook.view',
    'loan.view',
    'payment.create',
    'ledger.view',
    'expense.view',
  ];

  it('hides what only the whole organization may open', () => {
    expect(shown(at(accountant, 'ws'))).toEqual([
      'Stock',
      'Sales',
      'Overview',
      'Expenses',
      'Agent money',
    ]);
  });

  it('shows the dry mill only to somebody who works at one', () => {
    expect(shown(at(['drymill.read'], 'mill'))).toEqual(['Dry mill']);
    expect(shown(at(['drymill.read'], 'ws'))).toEqual([]);
    expect(shown(at(['dispatch.receive', 'labour.read'], 'mill'))).toEqual([]);
  });

  it('hides nothing for the type of site while the sites are unknown', () => {
    const groups = navFor(at(['drymill.read'], 'ws'));
    expect(groups.flatMap((g) => g.items.map((i) => i.label))).toEqual(['Dry mill']);
  });
});
