/**
 * Roles as something a reader can understand.
 *
 * A role is a bundle of permission codes — `collection.create`,
 * `payment.approve` — which say nothing on their own. The permission catalogue
 * (`GET /permissions`) gives each a module and a sentence, so the two together
 * are what explains a role.
 */
import type { Permission, Role } from './models';

export interface ShownPermission {
  code: string;
  /** From the catalogue, or the bare code if the catalogue does not know it. */
  description: string;
  /** Whether the signed-in user holds this permission themselves. */
  held: boolean;
}

export interface ModuleGroup {
  module: string;
  permissions: ShownPermission[];
}

/** Where a permission goes when the catalogue has never heard of it. */
const UNKNOWN_MODULE = 'other';

/**
 * One role's permissions, grouped by module and sorted for a stable read.
 *
 * A code the catalogue does not describe still appears, under "other": a role
 * granting a permission nobody can explain is exactly what someone reading
 * this screen needs to see, rather than something quietly dropped.
 */
export function groupByModule(
  codes: string[],
  catalogue: Permission[],
  holds: (code: string) => boolean,
): ModuleGroup[] {
  const known = new Map(catalogue.map((p) => [p.code, p]));
  const groups = new Map<string, ShownPermission[]>();

  for (const code of [...new Set(codes)].sort()) {
    const entry = known.get(code);
    // Not named `module`: that is the CommonJS global, and assigning it is a
    // Next.js lint error.
    const moduleName = entry?.module ?? UNKNOWN_MODULE;
    const permission: ShownPermission = {
      code,
      description: entry?.description ?? code,
      held: holds(code),
    };
    groups.set(moduleName, [...(groups.get(moduleName) ?? []), permission]);
  }

  return [...groups.entries()]
    .map(([module, permissions]) => ({ module, permissions }))
    .sort((a, b) => {
      // "other" last, since it is the bucket for what we cannot explain.
      if (a.module === UNKNOWN_MODULE) return 1;
      if (b.module === UNKNOWN_MODULE) return -1;
      return a.module.localeCompare(b.module);
    });
}

/** Whether a role matches a search term: its name, code, or any permission. */
export function roleMatches(role: Role, catalogue: Permission[], needle: string): boolean {
  const known = new Map(catalogue.map((p) => [p.code, p.description]));
  const haystack = [
    role.name,
    role.code,
    role.description,
    ...role.permissions,
    ...role.permissions.map((c) => known.get(c) ?? ''),
  ]
    .join(' ')
    .toLowerCase();
  return haystack.includes(needle);
}

/** Why a role cannot be granted by hand, or null when it can. */
export function whyNotAssignable(role: Role): string | null {
  if (role.assignable) return null;
  if (role.code === 'field_agent') {
    return 'Granted with a field agent profile, which also gives them an agent code and site assignments.';
  }
  if (role.code === 'transporter') {
    return 'Granted with a transporter profile, when that transporter is given their own login.';
  }
  return 'Every permission it holds is also in another role, so it is no longer offered.';
}

/** What makes somebody a Director: the permission to manage the organization itself. */
export const DIRECTOR_PERMISSION = 'organization.manage';

/** Whether the signed-in user is a Director, holding the organization's own permission across all of it. */
export function isDirector(
  permissions: { code: string; all_facilities: boolean }[] | undefined,
): boolean {
  return (permissions ?? []).some((p) => p.code === DIRECTOR_PERMISSION && p.all_facilities);
}

/**
 * Whether the signed-in user may change a Director: a Director, or whoever may give any role to
 * anyone (the cooperative administrator), as the API allows.
 */
export function mayChangeDirector(
  permissions: { code: string; all_facilities: boolean }[] | undefined,
): boolean {
  return (
    isDirector(permissions) ||
    (permissions ?? []).some((p) => p.code === 'member.grant_any_role' && p.all_facilities)
  );
}

/** The codes of the roles that make somebody a Director. */
export function directorRoleCodes(roles: Role[]): Set<string> {
  return new Set(
    roles.filter((r) => r.permissions.includes(DIRECTOR_PERMISSION)).map((r) => r.code),
  );
}

/**
 * The roles that can be handed out by hand. Whoever manages people may give any of them, the
 * Director's included; what they cannot do is give roles to themselves, which the API refuses.
 */
export function grantableRoles(roles: Role[]): Role[] {
  return roles.filter((r) => r.assignable);
}
