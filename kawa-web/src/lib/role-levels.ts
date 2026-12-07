/**
 * The level a person works at, and which of the predefined roles belong to it.
 *
 * This is what the registration screens offer. The API does not hold roles to levels (except the dry
 * mill's), so a role somebody already holds elsewhere stays as it is.
 */
import type { PlaceKind } from './role-rows';
import type { Role } from './models';

const ORG: PlaceKind[] = ['organization'];
const STATION: PlaceKind[] = ['organization', 'washing_station'];
const EVERY: PlaceKind[] = ['organization', 'washing_station', 'collection_site', 'dry_mill'];

/** The seeded roles. A role made by the organization is offered everywhere but the dry mill. */
const LEVELS: Record<string, PlaceKind[]> = {
  organization_admin: ORG,
  user_admin: ORG,
  branch_director: ['washing_station'],
  branch_admin: ['washing_station'],
  finance_manager: ORG,
  export_manager: ORG,
  weight_limit_manager: ORG,
  cooperative_admin: STATION,
  finance_officer: STATION,
  sales_manager: STATION,
  washing_station_manager: STATION,
  washing_station_staff: STATION,
  station_storekeeper: STATION,
  station_labour_clerk: STATION,
  warehouse_manager: STATION,
  weight_corrector: STATION,
  weight_difference_viewer: STATION,
  collection_site_manager: ['organization', 'washing_station', 'collection_site'],
  stock_approver: ['organization', 'washing_station', 'dry_mill'],
  auditor: EVERY,
  expense_clerk: EVERY,
  quality_inspector: EVERY,
};

/** Whether a role belongs to a level. */
export function offeredAt(role: Role, level: PlaceKind): boolean {
  if (role.needs_dry_mill) return level === 'dry_mill';
  const levels = LEVELS[role.code];
  if (levels) return levels.includes(level);
  return level !== 'dry_mill';
}

/** The roles of a level; every role where no level has to be chosen. */
export const rolesAt = (roles: Role[], level: PlaceKind | undefined): Role[] =>
  level ? roles.filter((r) => offeredAt(r, level)) : roles;

/** The roles somebody may give: all of them with member.manage everywhere, else a station's jobs. */
export const rolesGivenBy = (roles: Role[], wholeOrganization: boolean): Role[] =>
  wholeOrganization ? roles : roles.filter((r) => r.station_delegable);

/** What the API serves only to somebody holding it for the whole organization. */
const WHOLE_ORGANIZATION_ONLY = new Set([
  'approval.manage',
  'agent.manage',
  'audit.read',
  'cashbook.record',
  'cashbook.view',
  'expense.manage',
  'facility.manage',
  'farmer.merge',
  'grade.manage',
  'ledger.view',
  'loan.record',
  'loan.view',
  'member.grant_any_role',
  'organization.manage',
  'payment.approve',
  'pricing.approve',
  'role.manage',
  'second_payment.approve',
  'session.create',
  'session.reopen',
  'stock.tolerance.manage',
  'transport.rates.manage',
  'weight.tolerance.manage',
]);

/** Whether a permission does anything for somebody holding it at this level. */
export const worksAt = (permission: string, level: PlaceKind | undefined): boolean =>
  !level || level === 'organization' || !WHOLE_ORGANIZATION_ONLY.has(permission);
