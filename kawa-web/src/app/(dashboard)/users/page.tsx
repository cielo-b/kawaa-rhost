'use client';

import Link from 'next/link';
import { Fragment, useState } from 'react';

import { Guard } from '@/components/guards';
import { PermissionsModal } from '@/components/permissions-modal';
import { ResetPasswordModal } from '@/components/reset-password-modal';
import { ActionMenu, type MenuAction } from '@/components/ui/action-menu';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import type { Agent, Member, Role, Transporter } from '@/lib/models';
import {
  combinePeople,
  editable,
  endpointFor,
  manageable,
  matches,
  personStatus,
  statusFor,
  type Person,
  type ProfileKind,
} from '@/lib/people';
import { errorMessage } from '@/lib/problem';
import { roleColor } from '@/lib/role-colors';
import { directorRoleCodes, mayChangeDirector } from '@/lib/roles';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function UsersPage() {
  return (
    <Guard permissions={['member.read', 'agent.read', 'transporter.read']}>
      <Users />
    </Guard>
  );
}

/** Their membership, if they have one: the only profile with roles to edit. */
function memberProfile(person: Person) {
  return person.profiles.find((p) => p.kind === 'member');
}

const KIND_LABEL: Record<ProfileKind, string> = {
  member: 'Dashboard',
  agent: 'Field agent',
  transporter: 'Transporter',
};

/** Which statuses count as showing, and how they read. */
const STATUS_TONE = {
  active: 'ok',
  deactivated: 'warn',
  mixed: 'info',
} as const;

const STATUS_LABEL = {
  active: 'Active',
  deactivated: 'Deactivated',
  mixed: 'Partly active',
} as const;

/**
 * Everyone who can sign in for this organization, in one place.
 *
 * The three profiles the API keeps — membership, field agent, transporter —
 * are merged into one row per person by `combinePeople`, because an agent is
 * always a member too and a transporter may be. Each profile keeps its own
 * status, since they mean different things: a suspended membership closes the
 * dashboard, while an inactive agent profile ends their site assignments and
 * stops their phone syncing.
 *
 * Deactivating here acts on every profile the signed-in user may change, which
 * is why a person can end up "partly active" — that is the truth, not a
 * rounding of it.
 */
function Users() {
  const session = useSession();

  /** The person whose deactivation is being confirmed. */
  const [asking, setAsking] = useState<string | null>(null);
  /** The person currently being changed, so one row at a time. */
  const [working, setWorking] = useState<string | null>(null);
  const [failure, setFailure] = useState('');
  /** The member whose permission exceptions are open in the dialog. */
  const [editingPermissions, setEditingPermissions] = useState<Member | null>(null);
  const [adding, setAdding] = useState(false);
  /** The member whose password is being reset in the dialog. */
  const [resetting, setResetting] = useState<Member | null>(null);
  /** What was last done to somebody's sign-in. */
  const [done, setDone] = useState('');
  /** The person whose two-step requirement is being confirmed. */
  const [askingTwoFactor, setAskingTwoFactor] = useState<string | null>(null);
  const [filter, setFilter] = useState<'all' | 'active' | 'deactivated'>('all');
  const [search, setSearch] = useState('');
  const [kind, setKind] = useState<ProfileKind | ''>('');
  const [roleFilter, setRoleFilter] = useState('');

  // Each list is guarded by its own read permission, so a role without one
  // never triggers a 403 and simply contributes nothing.
  const members = useResource<Member[]>(
    () => (session.can('member.read') ? api.all<Member>('/members') : Promise.resolve([])),
    [],
    [],
  );
  const agents = useResource<Agent[]>(
    () => (session.can('agent.read') ? api.all<Agent>('/agents') : Promise.resolve([])),
    [],
    [],
  );
  const transporters = useResource<Transporter[]>(
    () =>
      session.can('transporter.read') ? api.all<Transporter>('/transporters') : Promise.resolve([]),
    [],
    [],
  );

  // Which roles make a Director, so a Director can be told from everybody else. Roles are readable
  // with role.read; without it nobody is marked, and the API still refuses what it must.
  const roles = useResource<Role[]>(
    () => (session.can('role.read') ? api.items<Role>('/roles') : Promise.resolve([])),
    [],
    [],
  );
  const viewerIsDirector = mayChangeDirector(session.me?.permissions);

  const loading = members.isLoading || agents.isLoading || transporters.isLoading;
  const error = members.error ?? agents.error ?? transporters.error;

  const people = combinePeople(
    members.value,
    agents.value,
    transporters.value,
    directorRoleCodes(roles.value),
  );
  const needle = search.trim().toLowerCase();
  const shown = people.filter((p) => {
    if (needle && !matches(p, needle)) return false;
    if (kind && !p.profiles.some((x) => x.kind === kind)) return false;
    if (roleFilter && !p.roles.some((r) => r.label === roleFilter)) return false;
    if (filter === 'all') return true;
    const status = personStatus(p);
    return filter === 'active' ? status !== 'deactivated' : status !== 'active';
  });

  const holding = (k: ProfileKind) => people.filter((p) => p.profiles.some((x) => x.kind === k));
  const deactivatedCount = people.filter((p) => personStatus(p) === 'deactivated').length;
  const filtering = needle !== '' || kind !== '' || roleFilter !== '' || filter !== 'all';
  const roleOptions = [...new Set(people.flatMap((p) => p.roles.map((r) => r.label)))]
    .sort((a, b) => a.localeCompare(b))
    .map((label) => ({ value: label, label }));

  const reloadAll = () => {
    members.reload();
    agents.reload();
    transporters.reload();
  };

  /**
   * Changes every profile this user may act on. They are separate endpoints,
   * so a later one can fail after an earlier one succeeded; the message names
   * what did not change and the reloaded rows show where it got to.
   */
  const setActive = async (person: Person, active: boolean, reason = '') => {
    setFailure('');
    setWorking(person.key);
    const targets = manageable(person, session.can, viewerIsDirector).filter(
      (p) => p.active !== active,
    );
    const failed: string[] = [];
    for (const profile of targets) {
      try {
        await api.patch(endpointFor(profile), {
          status: statusFor(profile.kind, active),
          ...(reason.trim() && profile.kind === 'member' ? { reason: reason.trim() } : {}),
        });
      } catch (e) {
        failed.push(`${KIND_LABEL[profile.kind]}: ${errorMessage(e)}`);
      }
    }
    if (failed.length) setFailure(failed.join('\n'));
    else setAsking(null);
    setWorking(null);
    reloadAll();
  };

  /** Requires, or stops requiring, two-step sign-in for a member. */
  const setTwoFactorRequired = async (person: Person, required: boolean) => {
    const member = memberProfile(person);
    if (!member) return;
    setFailure('');
    setWorking(person.key);
    try {
      await api.put(`/members/${member.id}/2fa/require`, { required });
      setAskingTwoFactor(null);
    } catch (e) {
      setFailure(errorMessage(e));
    }
    setWorking(null);
    members.reload();
  };

  /** Clears a lock left by wrong passwords, so they can try again at once. */
  const unlock = async (person: Person, memberId: string) => {
    setFailure('');
    setDone('');
    setWorking(person.key);
    try {
      await api.post(`/members/${memberId}/unlock`);
      setDone(`${person.name} can sign in again.`);
    } catch (e) {
      setFailure(errorMessage(e));
    }
    setWorking(null);
    members.reload();
  };

  const canAddMember = session.can('member.manage');
  const canAddAgent = session.can('agent.manage');
  const canAddTransporter = session.can('transporter.manage');
  const canAdd = canAddMember || canAddAgent || canAddTransporter;

  const KIND_TABS: { value: ProfileKind | ''; label: string; count: number }[] = [
    { value: '', label: 'Everyone', count: people.length },
    { value: 'member', label: 'Dashboard users', count: holding('member').length },
    { value: 'agent', label: 'Field agents', count: holding('agent').length },
    { value: 'transporter', label: 'Transporters', count: holding('transporter').length },
  ];

  return (
    <>
      <PageHeader
        title="Users"
        subtitle="Everyone who can sign in: on the dashboard, in the Kawaa app, or both."
      >
        {canAdd ? <Button onPress={() => setAdding(true)}>Add person</Button> : null}
      </PageHeader>

      {loading ? (
        <Loading label="Loading users…" />
      ) : error ? (
        <Banner kind="danger">{errorMessage(error)}</Banner>
      ) : people.length === 0 ? (
        <Empty
          title="Nobody yet"
          hint="Add the people who run this organization in the dashboard, and the field agents who buy coffee on the phone."
        >
          {canAdd ? <Button onPress={() => setAdding(true)}>Add person</Button> : null}
        </Empty>
      ) : (
        <>
          {failure ? (
            <div className="mb-4">
              <Banner kind="danger">{failure}</Banner>
            </div>
          ) : null}

          {done ? (
            <div className="mb-4">
              <Banner kind="ok">{done}</Banner>
            </div>
          ) : null}

          <div className="mb-3">
            <label className="block">
              <span className="sr-only">Search by name, phone, email, role or site</span>
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search by name, phone, email, role or site…"
                className="w-full rounded-field border border-line bg-white px-4 py-3 text-[15px] text-ink placeholder:text-muted/60"
              />
            </label>
          </div>

          <fieldset className="mb-4 flex flex-wrap items-center gap-2">
            <legend className="sr-only">Kind of user</legend>
            {KIND_TABS.map((t) => (
              <label
                key={t.value || 'all'}
                className={`cursor-pointer rounded-full border px-4 py-1.5 text-sm font-semibold ${
                  kind === t.value
                    ? 'border-transparent bg-brand text-white'
                    : 'border-line bg-white text-ink hover:bg-brand-soft'
                } has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2`}
              >
                <input
                  type="radio"
                  name="user-kind"
                  className="sr-only"
                  checked={kind === t.value}
                  onChange={() => setKind(t.value)}
                />
                {t.label} <span className="opacity-75">{t.count}</span>
              </label>
            ))}
            <label className="ml-auto flex items-center gap-2 text-sm text-muted">
              Role
              <Select
                value={roleFilter}
                onChange={setRoleFilter}
                options={roleOptions}
                placeholder="Any role"
                className="rounded-field border border-line bg-white px-3 py-1.5 text-sm font-semibold text-ink"
              />
            </label>
            <label className="flex items-center gap-2 text-sm text-muted">
              Show
              <select
                value={filter}
                onChange={(e) => setFilter(e.target.value as typeof filter)}
                className="rounded-field border border-line bg-white px-3 py-1.5 text-sm font-semibold text-ink"
              >
                <option value="all">All</option>
                <option value="active">Active only</option>
                <option value="deactivated">
                  Deactivated only{deactivatedCount ? ` (${deactivatedCount})` : ''}
                </option>
              </select>
            </label>
          </fieldset>

          <p className="mb-2 text-sm text-muted" role="status">
            {filtering ? `${shown.length} of ${people.length} people` : `${people.length} people`}
            {filtering ? (
              <>
                {' · '}
                <button
                  type="button"
                  onClick={() => {
                    setSearch('');
                    setKind('');
                    setRoleFilter('');
                    setFilter('all');
                  }}
                  className="font-semibold text-brand-dark underline"
                >
                  Clear filters
                </button>
              </>
            ) : null}
          </p>

          {shown.length === 0 ? (
            <Empty title="No one matches" hint="Try a different search, or clear the filters." />
          ) : (
            <Table caption="Everyone who can sign in for this organization">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Person
                  </th>
                  <th scope="col" className={TH}>
                    Type
                  </th>
                  <th scope="col" className={TH}>
                    Roles
                  </th>
                  <th scope="col" className={TH}>
                    Sites
                  </th>
                  <th scope="col" className={TH}>
                    Status
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((person) => {
                  const status = personStatus(person);
                  const canChange = manageable(person, session.can, viewerIsDirector);
                  const isSelf = person.profiles.some(
                    (p) => p.kind === 'member' && p.id === session.me?.member_id,
                  );
                  const member = memberProfile(person);
                  const mayEdit =
                    session.can('member.manage') && editable(person, viewerIsDirector) && member;
                  const record = members.value.find((x) => x.id === member?.id);
                  const needsTwoFactor = record?.two_factor_required ?? false;
                  const locked = Boolean(record?.locked_until);
                  const actions: MenuAction[] = [];
                  if (mayEdit) {
                    actions.push({
                      label: 'Edit details and roles',
                      href: `/users/edit?member=${encodeURIComponent(member.id)}`,
                    });
                    if (!isSelf) {
                      actions.push({
                        label: needsTwoFactor
                          ? 'Stop requiring two-step'
                          : 'Require two-step sign-in',
                        onSelect: () => {
                          setFailure('');
                          setAskingTwoFactor(person.key);
                        },
                      });
                      actions.push({
                        label: 'Reset password',
                        onSelect: () => {
                          setFailure('');
                          setDone('');
                          if (record) setResetting(record);
                        },
                      });
                      actions.push({
                        label: locked ? 'Reset lock' : 'Reset lock (not locked)',
                        disabled: !locked || working !== null,
                        onSelect: () => void unlock(person, member.id),
                      });
                      // Exceptions reach across the organization, so a station's manager has none.
                      if (session.canOrgWide('member.manage')) {
                        actions.push({
                          label: 'Edit permission',
                          onSelect: () => {
                            const m = members.value.find((x) => x.id === member.id);
                            if (m) setEditingPermissions(m);
                          },
                        });
                      }
                    }
                  }
                  if (canChange.length > 0 && !isSelf) {
                    actions.push(
                      status === 'active'
                        ? {
                            label: 'Deactivate',
                            danger: true,
                            disabled: working !== null,
                            onSelect: () => {
                              setFailure('');
                              setAsking(person.key);
                            },
                          }
                        : {
                            label: 'Activate',
                            disabled: working !== null,
                            onSelect: () => void setActive(person, true),
                          },
                    );
                  }
                  return (
                    <Fragment key={person.key}>
                      <tr className={status === 'deactivated' ? 'bg-line/20 text-muted' : ''}>
                        <th scope="row" className={`${TD} font-normal`}>
                          <span className="block font-semibold text-ink">{person.name}</span>
                          <span className="block text-xs text-muted">
                            {person.hasLogin
                              ? (person.identifier ?? '—')
                              : 'No login — an agent records for them'}
                          </span>
                          {person.email && person.email !== person.identifier ? (
                            <span className="block text-xs break-all text-muted">
                              {person.email}
                            </span>
                          ) : null}
                        </th>
                        <td className={TD}>{kindsOf(person)}</td>
                        <td className={TD}>
                          {person.roles.length ? (
                            <span className="flex flex-wrap gap-1.5">
                              {person.roles.map((r) => (
                                <span
                                  key={`${r.label}${r.site ?? ''}`}
                                  className={`inline-block rounded-full px-2.5 py-0.5 text-xs font-bold ${roleColor(r.label)}`}
                                >
                                  {r.label}
                                  {session.isRegulator
                                    ? ''
                                    : ` · ${r.site ?? 'Whole organization'}`}
                                </span>
                              ))}
                            </span>
                          ) : (
                            '—'
                          )}
                          {needsTwoFactor ? (
                            <span className="mt-1.5 block">
                              <Tag kind="info">Two-step required</Tag>
                            </span>
                          ) : null}
                        </td>
                        <td className={TD}>
                          {person.sites.length ? person.sites.join(', ') : '—'}
                        </td>
                        <td className={TD}>
                          <Tag kind={STATUS_TONE[status]}>{STATUS_LABEL[status]}</Tag>
                          {locked ? (
                            <span className="mt-1 block">
                              <Tag kind="danger">Locked</Tag>
                            </span>
                          ) : null}
                          {status === 'mixed' ? (
                            <span className="mt-0.5 block text-xs text-muted">
                              {person.profiles
                                .filter((p) => !p.active)
                                .map((p) => `${KIND_LABEL[p.kind]} off`)
                                .join(', ')}
                            </span>
                          ) : null}
                        </td>
                        <td className={`${TD} text-right`}>
                          <span className="inline-flex items-center gap-2">
                            {working === person.key ? (
                              <span
                                role="status"
                                className="inline-flex items-center gap-2 text-xs text-muted"
                              >
                                <span
                                  aria-hidden="true"
                                  className="size-4 animate-spin rounded-full border-2 border-current border-t-transparent"
                                />
                                Working…
                              </span>
                            ) : null}
                            {canChange.length > 0 && isSelf ? (
                              <span className="text-xs text-muted">You</span>
                            ) : null}
                            {actions.length > 0 ? (
                              <ActionMenu label={`Actions for ${person.name}`} actions={actions} />
                            ) : null}
                          </span>
                        </td>
                      </tr>
                      {askingTwoFactor === person.key || asking === person.key ? (
                        <tr>
                          <td className={TD} colSpan={6}>
                            {askingTwoFactor === person.key ? (
                              <div>
                                <Confirm
                                  title={
                                    needsTwoFactor
                                      ? `Stop requiring two-step sign-in for ${person.name}?`
                                      : `Require two-step sign-in for ${person.name}?`
                                  }
                                  detail={
                                    needsTwoFactor
                                      ? 'They keep it if they have already set it up, but can turn it off themselves.'
                                      : 'They are signed out now. At their next sign-in they must set up an authenticator app before they can get in, and they cannot turn it off afterwards. The Kawaa phone app does not support this yet, so do not require it for a field agent who signs in on the phone.'
                                  }
                                  confirmLabel={needsTwoFactor ? 'Stop requiring' : 'Require'}
                                  busy={working === person.key}
                                  onConfirm={() =>
                                    void setTwoFactorRequired(person, !needsTwoFactor)
                                  }
                                  onCancel={() => setAskingTwoFactor(null)}
                                />
                              </div>
                            ) : null}
                            {asking === person.key ? (
                              <div>
                                <Confirm
                                  title={`Deactivate ${person.name}?`}
                                  detail={deactivateDetail(canChange.map((p) => p.kind))}
                                  confirmLabel="Deactivate"
                                  reasonLabel="Reason (kept in the audit log)"
                                  danger
                                  busy={working === person.key}
                                  onConfirm={(reason) => void setActive(person, false, reason)}
                                  onCancel={() => setAsking(null)}
                                />
                              </div>
                            ) : null}
                          </td>
                        </tr>
                      ) : null}
                    </Fragment>
                  );
                })}
              </tbody>
            </Table>
          )}
        </>
      )}

      {adding ? (
        <Modal label="Add a person" size="md" onClose={() => setAdding(false)}>
          <ModalBody title="Who are you adding?">
            <ul className="flex flex-col gap-3">
              {canAddMember ? (
                <AddChoice
                  href="/members/new"
                  title="Dashboard user"
                  hint="Someone who signs in on this website: a director, accountant, manager."
                />
              ) : null}
              {canAddAgent ? (
                <AddChoice
                  href="/agents/new"
                  title="Field agent"
                  hint="Someone who buys coffee on the Kawaa phone app at a site."
                />
              ) : null}
              {canAddTransporter ? (
                <AddChoice
                  href="/transporters/new"
                  title="Transporter"
                  hint="Someone who carries coffee from collection points to the station."
                />
              ) : null}
            </ul>
            <div className="mt-4 flex justify-end">
              <Button variant="ghost" onPress={() => setAdding(false)}>
                Cancel
              </Button>
            </div>
          </ModalBody>
        </Modal>
      ) : null}

      {resetting ? (
        <ResetPasswordModal
          member={resetting}
          onClose={() => setResetting(null)}
          onDone={() => {
            setDone(`New password set for ${resetting.full_name}. Give it to them yourself.`);
            setResetting(null);
            members.reload();
          }}
        />
      ) : null}

      {editingPermissions ? (
        <PermissionsModal member={editingPermissions} onClose={() => setEditingPermissions(null)} />
      ) : null}
    </>
  );
}

/** "Dashboard user, Field agent": what kinds of sign-in they have, in plain words. */
function kindsOf(person: Person): string {
  return person.profiles.map((p) => KIND_LABEL[p.kind]).join(' + ');
}

function AddChoice({ href, title, hint }: { href: string; title: string; hint: string }) {
  return (
    <li>
      <Link
        href={href}
        className="block rounded-card border border-line px-4 py-3 no-underline hover:bg-brand-soft"
      >
        <span className="block font-semibold text-ink">{title}</span>
        <span className="block text-sm text-muted">{hint}</span>
      </Link>
    </li>
  );
}

/**
 * Says what deactivating will actually do, which depends on what they hold.
 *
 * It must not promise that activating undoes it. Ending an agent's or a
 * transporter's assignment revokes their site role as well, and setting the
 * status back to active does not put either back — they have to be assigned a
 * site again. Only a membership is truly reversible.
 */
function deactivateDetail(kinds: ProfileKind[]): string {
  const effects: string[] = [];
  if (kinds.includes('member')) effects.push('they lose access to this dashboard');
  if (kinds.includes('agent')) effects.push('their field agent site assignments end');
  if (kinds.includes('transporter')) effects.push('their transporter site assignments end');
  const list =
    effects.length > 1
      ? `${effects.slice(0, -1).join(', ')} and ${effects[effects.length - 1]}`
      : (effects[0] ?? 'nothing changes');

  const endsAssignments = kinds.includes('agent') || kinds.includes('transporter');
  const restore = endsAssignments
    ? 'Activating them again restores the login, but not the ended site assignments: those have to be given back one by one.'
    : 'You can activate them again at any time.';

  return `On their next request ${list}. Their Kawaa login itself is untouched and nothing they recorded is changed. ${restore}`;
}
