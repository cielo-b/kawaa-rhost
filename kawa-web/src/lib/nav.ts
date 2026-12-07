import type { IconName } from '@/components/ui/nav-icon';
import type { AdminLevel, FacilityType } from './models';

/**
 * What this user may see, and what to call them.
 *
 * Both functions take only the three things they need, rather than the whole
 * session, so a test can describe a user by what they hold without standing up
 * any HTTP.
 */
export interface Permissions {
  /** Holding the permission, optionally at one site. */
  can: (code: string, facilityId?: string | null) => boolean;
  /** Holding any one of these permissions, anywhere. */
  canAny: (...codes: string[]) => boolean;
  /** Holding the permission for the whole organization, not only at some sites. */
  canOrgWide: (code: string) => boolean;
  /**
   * A system or country administrator working outside any organization. Such a
   * user belongs to no organization by design, so this is what separates them
   * from a member whose account has not been set up yet.
   */
  inAdminMode: boolean;
  /** The tier administered, or null for an ordinary member. */
  adminLevel: AdminLevel | null;
  /** The active organization is a regulator, which oversees cooperatives rather than running one. */
  isRegulator?: boolean;
  /** The active organization mills its own parchment. */
  hasDryMill?: boolean;
}

export interface NavItem {
  path: string;
  label: string;
  /** Which glyph to draw beside the label; see components/ui/nav-icon.tsx. */
  icon: IconName;
  /** The user needs at least one of these to see the item. */
  permissions?: string[];
  /** The API serves this only to somebody holding one of them for the whole organization. */
  orgWide?: true;
  /** About sites of these types, so shown only to somebody holding one of them at such a site. */
  at?: FacilityType[];
  /** Shown only to a system or national administrator outside an organization. */
  adminOnly?: true;
  /** Shown only to a member of a regulator organization. */
  regulatorOnly?: true;
  /** Shown only where the organization has a dry mill. */
  dryMillOnly?: true;
  /** Shown only to a system administrator. */
  systemOnly?: true;
  /** Lit only on exactly this path, for an item whose path is a prefix of its neighbours'. */
  exact?: true;
  /** Other pages that belong to this item, so it stays lit on them. */
  also?: string[];
}

export interface NavGroup {
  label: string;
  items: NavItem[];
}

/**
 * The whole navigation menu, with the permission each entry needs. This is the
 * single place that decides what a role sees: there is no per-role menu, because
 * organizations may define their own roles, so only permissions are reliable
 * (the same rule the API follows).
 *
 * The groups follow the work, not the order things were built: what happens at
 * the dry mill and the station, what is sold and who owes for it, the money that
 * moves, the records to look things up in, the people, and last the settings that are
 * touched rarely. Home is not here: the layout always shows it. A page that is
 * reachable from another (agent statements from agent money) has no link of its
 * own, and keeps its neighbour lit through `also`.
 *
 * Areas with no screens yet — quality, export — are left out on purpose rather
 * than shown as dead links.
 */
const MENU: NavGroup[] = [
  {
    label: 'Oversight',
    items: [
      {
        icon: 'chart',
        path: '/oversight/overview',
        label: 'Overview',
        regulatorOnly: true,
        permissions: ['oversight.view'],
      },
      {
        icon: 'shield',
        path: '/oversight',
        label: 'Cooperatives',
        exact: true,
        regulatorOnly: true,
        permissions: ['oversight.view'],
      },
      {
        icon: 'tag',
        path: '/oversight/minimum-prices',
        label: 'Minimum prices',
        regulatorOnly: true,
        permissions: ['oversight.view'],
      },
    ],
  },
  {
    label: 'Platform',
    items: [
      // Appointing administrators is the system tier's alone.
      { icon: 'shield', path: '/admins', label: 'Admins', systemOnly: true },
      // A national administrator onboards and supports cooperatives, so this is
      // not limited to the system tier.
      { icon: 'building', path: '/organizations', label: 'Organizations', adminOnly: true },
      // Either tier may read the rules; only the system tier changes them (the page says so).
      { icon: 'key', path: '/security', label: 'Security', adminOnly: true },
      // Running the platform itself, so the system tier's alone.
      { icon: 'chart', path: '/system-health', label: 'System health', systemOnly: true },
      // What every phone is offered to install, so the system tier's alone.
      { icon: 'phone', path: '/app-release', label: 'Phone app', systemOnly: true },
    ],
  },
  {
    label: 'Dry mill',
    items: [
      // Parchment received from the stations and the green coffee milled from it.
      {
        icon: 'box',
        path: '/dry-mill',
        at: ['dry_mill'],
        label: 'Dry mill',
        dryMillOnly: true,
        permissions: ['drymill.read'],
      },
    ],
  },
  {
    label: 'Washing station',
    items: [
      // What the receptionist weighed. Held by the Receptionist and Production
      // roles (dispatch.receive) and by site managers settling weight
      // differences (collection.verify); other roles do not see it.
      {
        icon: 'building',
        path: '/station',
        at: ['washing_station'],
        label: 'At the station',
        permissions: ['dispatch.receive', 'collection.verify'],
      },
      // The coffee the station holds: what came in on the weighed loads, what went
      // out, and the counts. The storekeeper keeps it on the phone; this is for the
      // manager who approves a count that does not match the books.
      {
        icon: 'box',
        path: '/stock',
        at: ['washing_station', 'dry_mill'],
        label: 'Stock',
        permissions: ['stock.read'],
      },
      // The casual labour a station hires by the day. The clerk who takes
      // attendance does it on the phone; this is for the manager who reviews,
      // locks a day and sees what handling coffee cost.
      {
        icon: 'users',
        path: '/labour',
        at: ['washing_station'],
        label: 'Daily workers',
        permissions: ['labour.read'],
      },
    ],
  },
  {
    label: 'Selling',
    items: [
      // What the washing stations sold from their stock, and what buyers have
      // paid for it. The API serves it to people who may see selling prices, and
      // the accountant, who records the payments, holds stock.payment.record.
      {
        icon: 'tag',
        path: '/finance/station-sales',
        at: ['washing_station', 'dry_mill'],
        label: 'Sales',
        permissions: ['stock.price.view', 'stock.price.set', 'stock.payment.record'],
      },
      // What each buyer owes and when it is due, and the money they paid in advance.
      {
        icon: 'inbox',
        path: '/finance/buyers',
        orgWide: true,
        label: 'Buyers',
        also: ['/finance/buyer-advances'],
        permissions: ['stock.payment.record', 'ledger.view'],
      },
    ],
  },
  {
    label: 'Finance',
    items: [
      // The accountant's starting point: what to approve, pay and chase. Only
      // for those who create, approve or execute payments, so a site manager who
      // merely counts cash goes straight to Agent money.
      {
        icon: 'chart',
        path: '/finance',
        label: 'Overview',
        exact: true,
        permissions: ['payment.create', 'payment.execute', 'cash.reimburse.approve'],
      },
      // Every movement of cash, bank and mobile money, and the one place to record
      // money in and out with its reason.
      {
        icon: 'coins',
        path: '/finance/cash-book',
        orgWide: true,
        label: 'Cash book',
        permissions: ['cashbook.view', 'cashbook.record'],
      },
      // What the cooperative spends. Anybody holding an expense permission sees it;
      // what they may do on it is decided on the page and by the API.
      {
        icon: 'receipt',
        path: '/finance/expenses',
        label: 'Expenses',
        permissions: ['expense.view', 'expense.record', 'expense.approve'],
      },
      // What the cooperative has borrowed and paid back.
      {
        icon: 'coins',
        path: '/finance/loans',
        orgWide: true,
        label: 'Loans',
        permissions: ['loan.view', 'loan.record'],
      },
      // Paying the farmers what is owed for the coffee bought, and second payments.
      // Drawn up, approved and paid by different people, so any of the four
      // permissions shows it.
      {
        icon: 'wallet',
        path: '/finance/farmer-payments',
        orgWide: true,
        label: 'Farmer payments',
        permissions: [
          'payment.create',
          'payment.approve',
          'payment.execute',
          'second_payment.approve',
        ],
      },
      // What each agent holds, has put in of their own, and has earned, and the
      // statements that pay it out (reached from here, so they have no link).
      //
      // The menu asks for a money permission rather than agent.read, so this
      // appears for the people who do the work — the accountant, the finance
      // manager, the site manager counting cash — and not for everyone who can
      // read an agent's profile. The pages themselves let agent.read in, since
      // the API does, and simply show no buttons.
      {
        icon: 'badge',
        path: '/finance/agent-cash',
        label: 'Agent money',
        also: ['/finance/agent-settlements'],
        permissions: ['cash.count', 'cash.float.issue', 'payment.create', 'cash.reimburse.approve'],
      },
    ],
  },
  {
    // What is looked up rather than worked on: the books, the entries behind them, and who changed what.
    label: 'Records',
    items: [
      // The books: every account and what was debited and credited.
      {
        icon: 'book',
        path: '/finance/books',
        orgWide: true,
        label: 'Books',
        permissions: ['ledger.view'],
      },
      // Every entry behind those figures, newest first, for finding out why an account says what it does.
      {
        icon: 'note',
        path: '/finance/journal',
        orgWide: true,
        label: 'Journal',
        permissions: ['ledger.view'],
      },
      // Who changed what. The API gives audit.read to Directors and Finance.
      {
        icon: 'shield',
        path: '/audit',
        orgWide: true,
        label: 'Audit log',
        permissions: ['audit.read'],
      },
    ],
  },
  {
    label: 'People',
    items: [
      { icon: 'leaf', path: '/farmers', label: 'Farmers', permissions: ['farmer.read'] },
      // Everyone with a login, in one list. The two below it stay for what each
      // kind has of its own — agent codes, vehicles, payout details — and for
      // adding someone.
      {
        icon: 'users',
        path: '/users',
        label: 'Users',
        also: ['/members'],
        permissions: ['member.read', 'agent.read', 'transporter.read'],
      },
      { icon: 'badge', path: '/agents', label: 'Agents', permissions: ['agent.read'] },
      {
        icon: 'truck',
        path: '/transporters',
        label: 'Transporters',
        permissions: ['transporter.read'],
      },
    ],
  },
  {
    // Touched rarely, so last.
    label: 'Settings',
    items: [
      // A season is the API's "session". Everyone who may see prices or work a
      // season may open this, matching the API's own read permissions for
      // /sessions — a site manager needs to know which season their site is in.
      {
        icon: 'calendar',
        path: '/seasons',
        label: 'Seasons',
        permissions: [
          'pricing.view',
          'session.create',
          'session.open',
          'session.close',
          'collection.create',
        ],
      },
      { icon: 'tag', path: '/pricing', label: 'Prices', permissions: ['pricing.view'] },
      // Grades are what a price is set against, so this sits with pricing. The
      // catalog is readable by any member; the menu asks for pricing.view so it
      // appears beside what it serves.
      { icon: 'scale', path: '/grades', label: 'Grades', permissions: ['pricing.view'] },
      { icon: 'pin', path: '/sites', label: 'Collection sites', permissions: ['facility.read'] },
      {
        icon: 'branches',
        path: '/branches',
        label: 'Washing stations',
        permissions: ['facility.read'],
      },
      // What the roles actually allow. Read-only: roles are seeded, and screens
      // gate on permissions rather than on role names.
      { icon: 'key', path: '/roles', label: 'Roles', permissions: ['role.read'] },
      // The limits a Director sets, on one page that shows where each stands:
      // how far two weighings may differ, how far a count may differ from the books,
      // when an expense needs approval, and who must approve and how many.
      {
        icon: 'sliders',
        path: '/limits',
        orgWide: true,
        label: 'Limits & approvals',
        also: ['/weight-limit', '/stock-limit', '/expense-settings', '/approval-rules'],
        permissions: [
          'weight.tolerance.manage',
          'stock.tolerance.manage',
          'expense.manage',
          'approval.manage',
        ],
      },
    ],
  },
];

/**
 * Whether an item is the page being shown. A prefix match, so Sites stays lit
 * while Add site is open, unless the item asks for an exact one.
 */
export function isActive(item: NavItem, pathname: string): boolean {
  const on = (path: string) => pathname === path || pathname.startsWith(`${path}/`);
  if (item.exact) return pathname === item.path;
  return on(item.path) || (item.also ?? []).some(on);
}

/** A site, as far as the menu cares about it. */
export interface MenuSite {
  id: string;
  type: FacilityType;
}

/**
 * The menu as this user may see it; groups with nothing in them are dropped. `sites` are the ones a
 * site-limited user can read; leave it out when they are not known, and no item is hidden for them.
 */
export function navFor(session: Permissions, sites?: MenuSite[]): NavGroup[] {
  const visible = (item: NavItem): boolean => {
    if (item.regulatorOnly && session.isRegulator !== true) return false;
    if (item.dryMillOnly && session.hasDryMill !== true) return false;
    if (item.systemOnly) return session.inAdminMode && session.adminLevel === 'system';
    if (item.adminOnly) return session.inAdminMode;
    if (!item.permissions) return true;
    if (item.orgWide) return item.permissions.some(session.canOrgWide);
    if (!session.canAny(...item.permissions)) return false;
    const { at, permissions } = item;
    if (!at || !sites) return true;
    return permissions.some(
      (p) =>
        session.canOrgWide(p) || sites.some((s) => at.includes(s.type) && session.can(p, s.id)),
    );
  };
  return MENU.map((g) => ({ ...g, items: g.items.filter(visible) })).filter(
    (g) => g.items.length > 0,
  );
}

/**
 * A short description of what this user is here to do, used on the home page
 * and in the top bar.
 *
 * It reads permissions, not role names, so a custom role still gets a sensible
 * heading — but the wording matches the seeded role names (migration 000015)
 * so the two do not contradict each other on screen.
 */
export function roleSummary(session: Permissions): string {
  if (session.inAdminMode) {
    return session.adminLevel === 'national' ? 'National administrator' : 'Platform administrator';
  }
  // A regulator's roles share nothing with a cooperative's.
  if (session.isRegulator) {
    if (session.can('member.manage')) return 'Regulator administrator';
    return session.can('oversight.records') ? 'Regulator inspector' : 'Regulator analyst';
  }
  // Most specific first. Several roles share a permission — a collection site
  // manager also counts cash, a cooperative administrator also receives
  // dispatches — so each branch is keyed on something the roles below it do
  // not hold.
  if (session.can('organization.manage')) return 'Director';
  // Runs a station: approves what leaves it and also pays, which no station role below does.
  if (
    session.can('stock.out.approve') &&
    session.can('labour.close') &&
    session.can('payment.create')
  )
    return 'Branch director';
  if (session.can('session.create') && session.can('pricing.create'))
    return 'Cooperative administrator';
  // Manages everybody's accounts and takes no part in the organization's work.
  if (session.canOrgWide('member.grant_any_role')) return 'Org Admin';
  // Looks after the people of a station without managing everybody's.
  if (session.can('member.manage') && !session.canOrgWide('member.manage')) return 'Branch admin';
  // Creating and executing payments is the accountant's, not the approver's.
  if (session.can('payment.create') || session.can('payment.execute')) return 'Accountant';
  if (session.can('pricing.approve') || session.can('payment.approve')) return 'Finance';
  if (session.can('drymill.record')) return 'Dry mill storekeeper';
  if (session.can('collection.verify') && session.can('collection.create'))
    return 'Collection site manager';
  // Production also settles a load that lost more weight than the tolerance,
  // which needs collection.verify; reception only takes the load in.
  if (session.can('dispatch.receive')) {
    return session.can('collection.verify') ? 'Production' : 'Receptionist';
  }
  if (session.can('collection.create')) return 'Agent';
  if (session.can('inventory.transfer') || session.can('inventory.adjust')) return 'Storekeeper';
  if (session.can('quality.inspect')) return 'Quality';
  if (session.can('audit.read')) return 'Auditor';
  if (session.can('expense.record')) return 'Expense recorder';
  return 'Member';
}
