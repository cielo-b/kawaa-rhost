import { describe, expect, it } from 'vitest';

import type { Agent, Member, Transporter } from './models';
import {
  changedDetails,
  combinePeople,
  detailsOf,
  editable,
  endpointFor,
  manageable,
  matches,
  personStatus,
  statusFor,
  type Person,
} from './people';

function member(over: Partial<Member> & { id: string; full_name: string }): Member {
  return {
    user_id: `u-${over.id}`,
    email: null,
    phone: null,
    status: 'active',
    roles: [],
    created_at: '2026-01-01T00:00:00Z',
    ...over,
  } as Member;
}

function agent(over: Partial<Agent> & { id: string; member_id: string; full_name: string }): Agent {
  return {
    agent_code: 'A0001',
    user_id: `u-${over.id}`,
    phone: null,
    email: null,
    employment_type: 'employee',
    payout_method: 'cash',
    payout_account: null,
    status: 'active',
    notes: null,
    assignments: [],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...over,
  } as Agent;
}

function transporter(over: Partial<Transporter> & { id: string; name: string }): Transporter {
  return {
    transporter_code: 'T0001',
    kind: 'individual',
    contact_person: null,
    phone: null,
    national_id_masked: null,
    vehicle_type: 'motorcycle',
    plate_number: null,
    member_id: null,
    has_login: false,
    payout_method: 'cash',
    payout_account: null,
    status: 'active',
    notes: null,
    assignments: [],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...over,
  } as Transporter;
}

const assignment = (name: string, ended: string | null = null) => ({
  id: `as-${name}`,
  facility_id: `f-${name}`,
  facility_code: name,
  facility_name: name,
  started_at: '2026-01-01T00:00:00Z',
  ended_at: ended,
});

describe('combinePeople', () => {
  it('lists an agent once, not twice, because an agent is also a member', () => {
    // The trap: the two endpoints both return the same person.
    const people = combinePeople(
      [member({ id: 'm1', full_name: 'Eric Nsengimana', phone: '+250788111222' })],
      [agent({ id: 'a1', member_id: 'm1', full_name: 'Eric Nsengimana' })],
      [],
    );
    expect(people).toHaveLength(1);
    expect(people[0]!.profiles.map((p) => p.kind)).toEqual(['member', 'agent']);
  });

  it('merges a transporter who is also a member', () => {
    const people = combinePeople(
      [member({ id: 'm1', full_name: 'Jean Bosco' })],
      [],
      [transporter({ id: 't1', name: 'Jean Bosco', member_id: 'm1', has_login: true })],
    );
    expect(people).toHaveLength(1);
    expect(people[0]!.profiles.map((p) => p.kind)).toEqual(['member', 'transporter']);
  });

  it('keeps a transporter with no membership as their own row', () => {
    const people = combinePeople([], [], [transporter({ id: 't1', name: 'Carrier' })]);
    expect(people).toHaveLength(1);
    expect(people[0]!.key).toBe('t1');
    // An agent records for them, so there is no login to deactivate.
    expect(people[0]!.hasLogin).toBe(false);
  });

  it('still gives an agent a row when members could not be read', () => {
    // A user with agent.read but not member.read gets an empty members list.
    const people = combinePeople([], [agent({ id: 'a1', member_id: 'm1', full_name: 'Eric' })], []);
    expect(people).toHaveLength(1);
    expect(people[0]!.profiles.map((p) => p.kind)).toEqual(['agent']);
  });

  it('collects the sites they still work at, ignoring ended assignments', () => {
    const people = combinePeople(
      [],
      [
        agent({
          id: 'a1',
          member_id: 'm1',
          full_name: 'Eric',
          assignments: [assignment('Kinigi'), assignment('Old Site', '2026-05-01T00:00:00Z')],
        }),
      ],
      [],
    );
    expect(people[0]!.sites).toEqual(['Kinigi']);
  });

  it('does not repeat a site a person reaches through two profiles', () => {
    const people = combinePeople(
      [member({ id: 'm1', full_name: 'Both' })],
      [
        agent({
          id: 'a1',
          member_id: 'm1',
          full_name: 'Both',
          assignments: [assignment('Kinigi')],
        }),
      ],
      [
        transporter({
          id: 't1',
          name: 'Both',
          member_id: 'm1',
          has_login: true,
          assignments: [assignment('Kinigi'), assignment('Mushubati')],
        }),
      ],
    );
    expect(people).toHaveLength(1);
    expect(people[0]!.sites).toEqual(['Kinigi', 'Mushubati']);
  });

  it('sorts by name so the list is stable across reloads', () => {
    const people = combinePeople(
      [member({ id: 'm2', full_name: 'Zacharie' }), member({ id: 'm1', full_name: 'Alice' })],
      [],
      [],
    );
    expect(people.map((p) => p.name)).toEqual(['Alice', 'Zacharie']);
  });

  it('carries each role with the site it is scoped to', () => {
    const people = combinePeople(
      [
        member({
          id: 'm1',
          full_name: 'Manager',
          roles: [
            {
              role_id: 'r1',
              code: 'collection_site_manager',
              name: 'Site Manager',
              facility_id: 'f1',
              facility_name: 'Kinigi',
            },
            {
              role_id: 'r2',
              code: 'organization_admin',
              name: 'Director',
              facility_id: null,
              facility_name: null,
            },
          ],
        }),
      ],
      [],
      [],
    );
    expect(people[0]!.roles).toEqual([
      { label: 'Site Manager', site: 'Kinigi' },
      { label: 'Director', site: null },
    ]);
  });
});

describe('personStatus', () => {
  const withProfiles = (statuses: { kind: 'member' | 'agent'; active: boolean }[]): Person => ({
    key: 'k',
    name: 'N',
    identifier: null,
    roles: [],
    sites: [],
    hasLogin: true,
    director: false,
    createdAt: '2026-01-01T00:00:00Z',
    profiles: statuses.map((s, i) => ({
      kind: s.kind,
      id: `p${i}`,
      status: s.active ? 'active' : 'inactive',
      active: s.active,
      permission: `${s.kind}.manage`,
    })),
  });

  it('is active only when every profile is', () => {
    expect(personStatus(withProfiles([{ kind: 'member', active: true }]))).toBe('active');
    expect(
      personStatus(
        withProfiles([
          { kind: 'member', active: true },
          { kind: 'agent', active: true },
        ]),
      ),
    ).toBe('active');
  });

  it('is deactivated when none is', () => {
    expect(
      personStatus(
        withProfiles([
          { kind: 'member', active: false },
          { kind: 'agent', active: false },
        ]),
      ),
    ).toBe('deactivated');
  });

  it('is mixed when the profiles disagree, which is a real state', () => {
    // A suspended membership closes the dashboard while an active agent
    // profile still syncs the phone. Showing one of them would be a lie.
    expect(
      personStatus(
        withProfiles([
          { kind: 'member', active: false },
          { kind: 'agent', active: true },
        ]),
      ),
    ).toBe('mixed');
  });
});

describe('manageable', () => {
  it('keeps only the profiles the permissions cover', () => {
    const person: Person = {
      key: 'k',
      name: 'N',
      identifier: null,
      roles: [],
      sites: [],
      hasLogin: true,
      director: false,
      createdAt: '2026-01-01T00:00:00Z',
      profiles: [
        { kind: 'member', id: 'm1', status: 'active', active: true, permission: 'member.manage' },
        { kind: 'agent', id: 'a1', status: 'active', active: true, permission: 'agent.manage' },
      ],
    };
    const canAgentsOnly = (p: string) => p === 'agent.manage';
    expect(manageable(person, canAgentsOnly).map((p) => p.kind)).toEqual(['agent']);
    expect(manageable(person, () => false)).toEqual([]);
  });
});

describe('statusFor and endpointFor', () => {
  it('words deactivation as each endpoint expects', () => {
    // The API is not uniform: a member is suspended, the others go inactive.
    expect(statusFor('member', false)).toBe('suspended');
    expect(statusFor('agent', false)).toBe('inactive');
    expect(statusFor('transporter', false)).toBe('inactive');
    expect(statusFor('member', true)).toBe('active');
    expect(statusFor('agent', true)).toBe('active');
  });

  it('points at the right endpoint per profile', () => {
    const p = (kind: 'member' | 'agent' | 'transporter', id: string) => ({
      kind,
      id,
      status: 'active',
      active: true,
      permission: `${kind}.manage`,
    });
    expect(endpointFor(p('member', 'm1'))).toBe('/members/m1');
    expect(endpointFor(p('agent', 'a1'))).toBe('/agents/a1');
    expect(endpointFor(p('transporter', 't1'))).toBe('/transporters/t1');
  });
});

describe('matches', () => {
  const person = {
    key: 'm1',
    name: 'Jeanne Mukamana',
    identifier: '+250788123456',
    roles: [{ label: 'Storekeeper', site: 'Kinigi' }],
    sites: ['Mushubati'],
    hasLogin: true,
    director: false,
    createdAt: '2026-01-01T00:00:00Z',
    profiles: [
      {
        kind: 'member' as const,
        id: 'm1',
        status: 'active',
        active: true,
        permission: 'member.manage',
      },
    ],
  };

  it('searches the name, however it is cased', () => {
    expect(matches(person, 'jeanne')).toBe(true);
    expect(matches(person, 'mukamana')).toBe(true);
  });

  it('searches what the row shows, not just the name', () => {
    // Someone looking for "Kinigi" or "Storekeeper" means the text in front
    // of them.
    expect(matches(person, 'storekeeper')).toBe(true);
    expect(matches(person, 'kinigi')).toBe(true);
    expect(matches(person, 'mushubati')).toBe(true);
    expect(matches(person, '788123')).toBe(true);
  });

  it('does not match something that is not there', () => {
    expect(matches(person, 'director')).toBe(false);
    expect(matches(person, 'zzz')).toBe(false);
  });
});

describe('changedDetails', () => {
  const before = { full_name: 'Jeanne Mukamana', email: 'jeanne@coop.rw', phone: '+250788123456' };

  it('sends only what changed, so an untouched field is never cleared', () => {
    // The bug this guards: PATCH treats a present field as "set it", and ""
    // as "clear it", so sending the whole form would wipe what was left alone.
    expect(changedDetails(before, { ...before, full_name: 'Jeanne Uwase' })).toEqual({
      full_name: 'Jeanne Uwase',
    });
  });

  it('sends nothing when nothing changed', () => {
    expect(changedDetails(before, { ...before })).toEqual({});
  });

  it('treats an emptied field as a deliberate clear', () => {
    expect(changedDetails(before, { ...before, email: '' })).toEqual({ email: '' });
  });

  it('ignores whitespace-only differences', () => {
    expect(changedDetails(before, { ...before, full_name: '  Jeanne Mukamana  ' })).toEqual({});
  });

  it('can change everything at once', () => {
    const after = { full_name: 'New Name', email: 'new@coop.rw', phone: '0788999888' };
    expect(changedDetails(before, after)).toEqual(after);
  });
});

describe('detailsOf', () => {
  it('turns nulls into empty strings, which is what an input holds', () => {
    expect(detailsOf({ full_name: 'A', email: null, phone: null })).toEqual({
      full_name: 'A',
      email: '',
      phone: '',
    });
  });
});

describe('a Director', () => {
  const asDirector = (director: boolean): Person => ({
    key: 'k',
    name: 'N',
    identifier: null,
    roles: [],
    sites: [],
    hasLogin: true,
    director,
    createdAt: '2026-01-01T00:00:00Z',
    profiles: [
      { kind: 'member', id: 'm1', status: 'active', active: true, permission: 'member.manage' },
    ],
  });
  const can = () => true;

  it('is recognised from the roles that make one', () => {
    const people = combinePeople(
      [
        member({
          id: 'm1',
          full_name: 'Boss',
          roles: [{ code: 'organization_admin', name: 'Director' }] as Member['roles'],
        }),
        member({
          id: 'm2',
          full_name: 'Clerk',
          roles: [{ code: 'finance_officer', name: 'Accountant' }] as Member['roles'],
        }),
      ],
      [],
      [],
      new Set(['organization_admin']),
    );
    expect(people.map((p) => [p.name, p.director])).toEqual([
      ['Boss', true],
      ['Clerk', false],
    ]);
  });

  it('is left out of what anybody but a Director may change', () => {
    expect(manageable(asDirector(true), can, false)).toEqual([]);
    expect(manageable(asDirector(true), can, true)).toHaveLength(1);
    expect(manageable(asDirector(false), can, false)).toHaveLength(1);
  });

  it('may be edited only by a Director', () => {
    expect(editable(asDirector(true), false)).toBe(false);
    expect(editable(asDirector(true), true)).toBe(true);
    expect(editable(asDirector(false), false)).toBe(true);
  });
});

describe('the order of people', () => {
  it('puts the newest first, whichever kind of profile they have', () => {
    const people = combinePeople(
      [
        member({ id: 'm1', full_name: 'Alice', created_at: '2026-01-10T08:00:00Z' }),
        member({ id: 'm2', full_name: 'Zacharie', created_at: '2026-03-01T08:00:00Z' }),
      ],
      [
        agent({
          id: 'a9',
          member_id: 'unseen',
          full_name: 'Bosco',
          created_at: '2026-02-01T08:00:00Z',
        }),
      ],
      [transporter({ id: 't1', name: 'Carrier', created_at: '2026-04-01T08:00:00Z' })],
    );
    expect(people.map((p) => p.name)).toEqual(['Carrier', 'Zacharie', 'Bosco', 'Alice']);
  });

  it('dates a person who is an agent too by when they were added, not by a later profile', () => {
    const people = combinePeople(
      [member({ id: 'm1', full_name: 'Marie', created_at: '2026-01-05T08:00:00Z' })],
      [
        agent({
          id: 'a1',
          member_id: 'm1',
          full_name: 'Marie',
          created_at: '2026-06-01T08:00:00Z',
        }),
      ],
      [],
    );
    expect(people).toHaveLength(1);
    expect(people[0]!.createdAt).toBe('2026-01-05T08:00:00Z');
  });

  it('falls back to the name for people added at the same moment, so the order is stable', () => {
    const at = '2026-02-02T08:00:00Z';
    const people = combinePeople(
      [
        member({ id: 'm2', full_name: 'Zed', created_at: at }),
        member({ id: 'm1', full_name: 'Abel', created_at: at }),
      ],
      [],
      [],
    );
    expect(people.map((p) => p.name)).toEqual(['Abel', 'Zed']);
  });
});

describe('email', () => {
  it('is kept beside the phone, and found by searching', () => {
    const person = combinePeople(
      [
        {
          id: 'm1',
          user_id: 'u1',
          full_name: 'Jeanne',
          phone: '+250788000001',
          email: 'jeanne@coop.rw',
          status: 'active',
          roles: [],
          created_at: '2026-01-01T00:00:00Z',
          two_factor_enabled: false,
          two_factor_required: false,
          locked_until: null,
          manageable: true,
        },
      ],
      [],
      [],
    )[0]!;
    expect(person.identifier).toBe('+250788000001');
    expect(person.email).toBe('jeanne@coop.rw');
    expect(matches(person, 'jeanne@coop')).toBe(true);
  });
});

describe('somebody beyond a station manager', () => {
  it('is listed, with their membership out of reach', () => {
    const [person] = combinePeople(
      [{ id: 'm1', full_name: 'D', roles: [], status: 'active', manageable: false } as never],
      [],
      [],
    );
    expect(manageable(person!, () => true)).toEqual([]);
    expect(editable(person!, true)).toBe(false);
  });
});
