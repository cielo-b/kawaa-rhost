/**
 * Everyone with a login, as one person per row.
 *
 * The API keeps three profiles, and a person can hold more than one: an agent
 * is always a member too (`agents.member_id`), and a transporter may be
 * (`transporters.member_id`, null when an agent records for them). Listing the
 * three endpoints' results end to end would show the same person two or three
 * times, each row with its own status, so they are merged here.
 *
 * Each profile keeps its own status, because they mean different things — a
 * suspended membership closes the dashboard, an inactive agent profile ends
 * their site assignments and stops the phone syncing. A person is therefore
 * "active" only when every profile they hold is, and "mixed" when they
 * disagree, which is a real state rather than a display problem.
 */
import type { Agent, Member, Transporter } from './models';

export type ProfileKind = 'member' | 'agent' | 'transporter';

/** One profile a person holds, and the id to change it by. */
export interface Profile {
  kind: ProfileKind;
  /** The profile's own id, which its PATCH endpoint takes. */
  id: string;
  /** As the API words it: suspended for a member, inactive for the others. */
  status: string;
  active: boolean;
  /** The permission needed to change this profile's status. */
  permission: string;
  /** A membership the viewer's permission does not reach, such as a station director's. */
  outOfReach?: boolean;
}

export interface RoleHeld {
  label: string;
  /** The site the role is scoped to, or null across the organization. */
  site: string | null;
}

export interface Person {
  /** Stable row key: the membership when there is one, else the profile. */
  key: string;
  name: string;
  /** Phone or email, or null for someone with no login of their own. */
  identifier: string | null;
  /** Their email address, which identifier leaves out where they also have a phone. */
  email?: string | null;
  roles: RoleHeld[];
  profiles: Profile[];
  /** Sites they currently work at, from agent and transporter assignments. */
  sites: string[];
  /** False for a transporter an agent records for, who has no login. */
  hasLogin: boolean;
  /** A Director, whom only another Director may change. */
  director: boolean;
  /** When they were added: their membership if they have one, else their agent or transporter profile. */
  createdAt: string;
}

/** Active when every profile is, deactivated when none is, else mixed. */
export type PersonStatus = 'active' | 'deactivated' | 'mixed';

export function personStatus(person: Person): PersonStatus {
  if (person.profiles.length === 0) return 'deactivated';
  if (person.profiles.every((p) => p.active)) return 'active';
  if (person.profiles.every((p) => !p.active)) return 'deactivated';
  return 'mixed';
}

/**
 * The profiles this user may actually change, given their permissions. Nobody but a Director may
 * change a Director's membership, so for anyone else that profile is left out.
 */
export function manageable(
  person: Person,
  can: (permission: string) => boolean,
  viewerIsDirector = true,
): Profile[] {
  return person.profiles.filter(
    (p) =>
      can(p.permission) &&
      !p.outOfReach &&
      (viewerIsDirector || !(person.director && p.kind === 'member')),
  );
}

/** Whether this user may edit the person's name, sign-in and roles. */
export function editable(person: Person, viewerIsDirector: boolean): boolean {
  return (viewerIsDirector || !person.director) && !person.profiles.some((x) => x.outOfReach);
}

/** The names of the sites an assignment list still points at. */
function activeSites(
  assignments: { facility_id: string; facility_name: string; ended_at: string | null }[],
): string[] {
  return assignments.filter((a) => a.ended_at === null).map((a) => a.facility_name);
}

/**
 * Merges the three lists into one person per row, newest first.
 *
 * Any list may be empty because its read permission is missing, which is why
 * nothing here assumes a member exists for a given agent: a user who may read
 * agents but not members still gets a usable row.
 */
export function combinePeople(
  members: Member[],
  agents: Agent[],
  transporters: Transporter[],
  /** Codes of the roles that make a Director, so a Director can be told from everybody else. */
  directorRoles: ReadonlySet<string> = new Set(),
): Person[] {
  const byMemberID = new Map<string, Person>();
  const people: Person[] = [];

  const add = (person: Person, memberID: string | null): Person => {
    people.push(person);
    if (memberID) byMemberID.set(memberID, person);
    return person;
  };

  for (const m of members) {
    add(
      {
        key: m.id,
        name: m.full_name,
        identifier: m.phone || m.email || null,
        email: m.email || null,
        roles: m.roles.map((r) => ({ label: r.name, site: r.facility_name })),
        profiles: [
          {
            kind: 'member',
            id: m.id,
            status: m.status,
            active: m.status === 'active',
            permission: 'member.manage',
            ...(m.manageable === false ? { outOfReach: true } : {}),
          },
        ],
        sites: [],
        hasLogin: true,
        director: m.roles.some((r) => directorRoles.has(r.code)),
        createdAt: m.created_at,
      },
      m.id,
    );
  }

  for (const a of agents) {
    const profile: Profile = {
      kind: 'agent',
      id: a.id,
      status: a.status,
      active: a.status === 'active',
      permission: 'agent.manage',
    };
    const existing = byMemberID.get(a.member_id);
    const sites = activeSites(a.assignments);
    if (existing) {
      existing.profiles.push(profile);
      existing.sites = [...new Set([...existing.sites, ...sites])];
      continue;
    }
    add(
      {
        key: a.id,
        name: a.full_name,
        identifier: a.phone || a.email || null,
        email: a.email || null,
        roles: [],
        profiles: [profile],
        sites,
        hasLogin: true,
        director: false,
        createdAt: a.created_at,
      },
      a.member_id,
    );
  }

  for (const t of transporters) {
    const profile: Profile = {
      kind: 'transporter',
      id: t.id,
      status: t.status,
      active: t.status === 'active',
      permission: 'transporter.manage',
    };
    const sites = activeSites(t.assignments);
    const existing = t.member_id ? byMemberID.get(t.member_id) : undefined;
    if (existing) {
      existing.profiles.push(profile);
      existing.sites = [...new Set([...existing.sites, ...sites])];
      continue;
    }
    add(
      {
        key: t.id,
        name: t.name,
        identifier: t.phone || null,
        email: null,
        roles: [],
        profiles: [profile],
        sites,
        // A transporter an agent records for has no login at all.
        hasLogin: t.has_login,
        director: false,
        createdAt: t.created_at,
      },
      t.member_id,
    );
  }

  // Newest first, like every other list. The three lists are merged here, so the order cannot come
  // from the API; a tie (people added together) falls back to the name so the order is stable.
  return people.sort(
    (a, b) => b.createdAt.localeCompare(a.createdAt) || a.name.localeCompare(b.name),
  );
}

/** What to PATCH a profile with to deactivate or restore it. */
export function statusFor(kind: ProfileKind, active: boolean): string {
  if (active) return 'active';
  // Members are suspended; agents and transporters go inactive.
  return kind === 'member' ? 'suspended' : 'inactive';
}

/** The endpoint that changes one profile's status. */
export function endpointFor(profile: Profile): string {
  switch (profile.kind) {
    case 'member':
      return `/members/${profile.id}`;
    case 'agent':
      return `/agents/${profile.id}`;
    case 'transporter':
      return `/transporters/${profile.id}`;
  }
}

/**
 * Whether a person matches a search term. Everything the row shows is
 * searchable, because a reader looking for "Kinigi" or "Director" means the
 * text in front of them, not a field name.
 */
export function matches(person: Person, needle: string): boolean {
  const haystack = [
    person.name,
    person.identifier ?? '',
    person.email ?? '',
    ...person.roles.flatMap((r) => [r.label, r.site ?? '']),
    ...person.sites,
    ...person.profiles.map((p) => p.kind),
  ]
    .join(' ')
    .toLowerCase();
  return haystack.includes(needle);
}

/**
 * The editable details of the person behind a membership.
 *
 * A type alias rather than an interface so it satisfies the form hook's
 * `Record<string, string>`: an interface gets no implicit index signature.
 */
export type MemberDetails = {
  full_name: string;
  email: string;
  phone: string;
};

/**
 * Only the details that actually changed.
 *
 * `PATCH /members/{id}/details` treats a field being present as "set it to
 * this", and an empty string as "clear it". Sending the whole form would
 * therefore clear anything the editor left alone, so an edit to a name alone
 * must send a name alone.
 */
export function changedDetails(
  before: MemberDetails,
  after: MemberDetails,
): Partial<MemberDetails> {
  const changed: Partial<MemberDetails> = {};
  for (const key of ['full_name', 'email', 'phone'] as const) {
    const was = before[key].trim();
    const now = after[key].trim();
    if (was !== now) changed[key] = now;
  }
  return changed;
}

/** The form's starting values for one member, as strings the inputs can hold. */
export function detailsOf(member: {
  full_name: string;
  email: string | null;
  phone: string | null;
}): MemberDetails {
  return {
    full_name: member.full_name,
    email: member.email ?? '',
    phone: member.phone ?? '',
  };
}
