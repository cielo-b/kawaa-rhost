'use client';

import { useRouter } from 'next/navigation';
import { useId, useState } from 'react';

import { Guard } from '@/components/guards';
import { LevelPicker, RoleAllows } from '@/components/role-where';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { email, required, useForm } from '@/lib/form';
import type { Facility, Member, Permission, Role } from '@/lib/models';
import { changedDetails, detailsOf, type MemberDetails } from '@/lib/people';
import { ApiError, errorMessage } from '@/lib/problem';
import { offeredAt, rolesAt, rolesGivenBy } from '@/lib/role-levels';
import {
  EVERYWHERE,
  grantsFrom,
  kindOf,
  newRow,
  rowsFrom,
  rowsProblem,
  type RoleRow,
} from '@/lib/role-rows';
import { directorRoleCodes, grantableRoles, mayChangeDirector } from '@/lib/roles';
import { useSession } from '@/lib/session';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

export default function EditUserPage() {
  return (
    <Guard permissions={['member.manage']}>
      <EditUser />
    </Guard>
  );
}

type Values = MemberDetails;

const SERVER_FIELDS = new Set<string>(['full_name', 'email', 'phone']);

/**
 * Edits one person: their name, how they sign in, and the roles they hold.
 *
 * Roles could not be changed at all until now — they were fixed when the member
 * was created — so this is the screen that unsticks anyone added with the wrong
 * one. The whole set is shown and the whole set is saved, matching
 * `PUT /members/{id}/roles`: anything removed here is removed there.
 *
 * Details and roles are two requests, so the save does them in order and says
 * which one failed if either does.
 */
function EditUser() {
  const router = useRouter();
  const memberId = useQueryParam('member');
  const rowsId = useId();

  const [roleProblem, setRoleProblem] = useState('');
  const [savingRoles, setSavingRoles] = useState(false);
  const [rows, setRows] = useState<RoleRow[] | null>(null);

  // The member list is what the Users screen already read, so this is warm.
  const members = useResource<Member[]>(
    () => (memberId ? api.all<Member>('/members') : Promise.resolve([])),
    [],
    [memberId],
  );
  const member = members.value.find((m) => m.id === memberId) ?? null;

  const session = useSession();
  const viewerIsDirector = mayChangeDirector(session.me?.permissions);
  const allRoles = useResource<Role[]>(() => api.items<Role>('/roles'), [], []);
  // A station's manager gives only the station's jobs, at their own sites.
  const everywhere = session.canOrgWide('member.manage');
  const roles = rolesGivenBy(grantableRoles(allRoles.value), everywhere);
  const directors = directorRoleCodes(allRoles.value);
  const roleOf = (code: string) => allRoles.value.find((r) => r.code === code);
  const needsMill = (code: string) => roleOf(code)?.needs_dry_mill === true;
  // A regulator has no sites, so its roles always cover the whole organization.
  const hasSites = !session.isRegulator;
  const facilities = useResource<Facility[]>(
    () => (hasSites ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [hasSites],
  );

  const sites = everywhere
    ? facilities.value
    : facilities.value.filter((f) => session.can('member.manage', f.id));

  // Start the role rows from what they hold, once it has loaded. A role that
  // is no longer assignable still shows, so saving does not silently drop it.
  const current: RoleRow[] = rows ?? (member ? rowsFrom(member.roles, sites) : []);

  const catalogue = useResource<Permission[]>(() => api.items<Permission>('/permissions'), [], []);
  const addRow = () =>
    setRows([...current, hasSites ? newRow() : { roleCode: '', places: [EVERYWHERE] }]);
  /** Moves a row to another level, dropping a role that does not belong there. */
  const setLevel = (index: number, next: RoleRow) => {
    const level = kindOf(next, sites);
    const role = roleOf(next.roleCode);
    setRow(index, role && level && !offeredAt(role, level) ? { ...next, roleCode: '' } : next);
  };
  const removeRow = (index: number) => setRows(current.filter((_, i) => i !== index));
  const setRow = (index: number, patch: Partial<RoleRow>) =>
    setRows(current.map((r, i) => (i === index ? { ...r, ...patch } : r)));

  /** Saves the roles on their own, so one failure does not hide the other. */
  const saveRoles = async () => {
    if (!memberId) return;
    setRoleProblem('');
    const problem = rowsProblem(current, needsMill);
    if (problem) {
      setRoleProblem(problem);
      return;
    }
    setSavingRoles(true);
    try {
      await api.put<Member>(`/members/${memberId}/roles`, {
        roles: grantsFrom(current),
      });
      setRows(null);
      members.reload();
      setRoleProblem('');
    } catch (e) {
      setRoleProblem(errorMessage(e));
    } finally {
      setSavingRoles(false);
    }
  };

  if (!memberId) {
    return (
      <>
        <PageHeader title="Edit user">
          <LinkButton href="/users" variant="ghost">
            Back to users
          </LinkButton>
        </PageHeader>
        <Banner kind="warn">No person was named. Open this page from the Users list.</Banner>
      </>
    );
  }

  if (members.isLoading) return <Loading label="Loading…" />;
  if (!member) {
    return (
      <>
        <PageHeader title="Edit user">
          <LinkButton href="/users" variant="ghost">
            Back to users
          </LinkButton>
        </PageHeader>
        <Banner kind="danger">
          That person is not a member of this organization. A field agent or transporter who is not
          a member is edited on their own screen.
        </Banner>
      </>
    );
  }

  if (!member.manageable) {
    return (
      <>
        <PageHeader title={`Edit ${member.full_name}`}>
          <LinkButton href="/users" variant="ghost">
            Back to users
          </LinkButton>
        </PageHeader>
        <Banner kind="warn">
          You cannot change this person. Ask whoever manages the organization’s users.
        </Banner>
      </>
    );
  }

  // A Director, or whoever may give any role, may change a Director; the API refuses anybody else.
  if (!viewerIsDirector && member.roles.some((r) => directors.has(r.code))) {
    return (
      <>
        <PageHeader title={`Edit ${member.full_name}`}>
          <LinkButton href="/users" variant="ghost">
            Back to users
          </LinkButton>
        </PageHeader>
        <Banner kind="warn">
          Only a director, or an administrator who can give any role, can change a director.
        </Banner>
      </>
    );
  }

  return (
    <>
      <PageHeader
        title={`Edit ${member.full_name}`}
        subtitle="Their name, how they sign in, and the roles they hold here."
      >
        <LinkButton href="/users" variant="ghost">
          Back to users
        </LinkButton>
      </PageHeader>

      <div className="flex max-w-2xl flex-col gap-5">
        {/* Mounted only now, so useForm starts from the real values: it reads
            `initial` once, on its first render, and the member arrives later. */}
        <MemberDetailsForm member={member} onSaved={() => router.push('/users')} />

        <ResetTwoFactor member={member} />

        <Card heading="Roles">
          {allRoles.isLoading || facilities.isLoading ? (
            <Loading label="Loading roles…" />
          ) : (
            <>
              <p className="mb-4 text-sm text-muted">
                This is the whole set: anything removed here is taken away when you save.
                {hasSites
                  ? ' Choose the level and its sites, then a role of that level. Roles that come with their own profile — a field agent’s, a transporter’s — are not listed, because they are granted with that profile instead.'
                  : null}
              </p>

              <ul className="flex flex-col gap-3">
                {current.map((row, i) => {
                  const level = hasSites ? kindOf(row, sites) : undefined;
                  const offered = !hasSites ? roles : level ? rolesAt(roles, level) : [];
                  const held = roleOf(row.roleCode);
                  return (
                    <li
                      key={i}
                      className="flex flex-col gap-3 rounded-field border border-line p-3"
                    >
                      {hasSites ? (
                        <LevelPicker
                          row={row}
                          sites={sites}
                          wholeOrganization={everywhere}
                          onChange={(next) => setLevel(i, next)}
                        />
                      ) : null}
                      <div className="flex flex-wrap items-end gap-3">
                        <div className="flex min-w-48 flex-1 flex-col gap-1.5">
                          <label
                            htmlFor={`${rowsId}-role-${i}`}
                            className="text-sm font-semibold text-ink"
                          >
                            Role
                          </label>
                          <Select
                            id={`${rowsId}-role-${i}`}
                            className="w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px]"
                            value={row.roleCode}
                            onChange={(roleCode) => setRow(i, { roleCode })}
                            placeholder={
                              hasSites && !level ? 'Choose the level first…' : 'Choose a role…'
                            }
                            options={[
                              ...offered.map((r) => ({ value: r.code, label: r.name })),
                              // A role they hold that is not offered here stays selectable, so
                              // saving does not silently drop it.
                              ...(row.roleCode && !offered.some((r) => r.code === row.roleCode)
                                ? [{ value: row.roleCode, label: held?.name ?? row.roleCode }]
                                : []),
                            ]}
                          />
                        </div>
                        <Button variant="ghost" size="sm" onPress={() => removeRow(i)}>
                          Remove
                        </Button>
                      </div>
                      {held ? (
                        <RoleAllows role={held} level={level} catalogue={catalogue.value} />
                      ) : null}
                    </li>
                  );
                })}
                {current.length === 0 ? (
                  <li className="rounded-field border border-dashed border-line px-4 py-3 text-sm text-muted">
                    No role. They can sign in and do nothing.
                  </li>
                ) : null}
              </ul>

              <div className="mt-3 flex flex-wrap gap-2">
                <Button variant="ghost" size="sm" onPress={addRow}>
                  Add another role
                </Button>
                <Button size="sm" busy={savingRoles} onPress={() => void saveRoles()}>
                  Save roles
                </Button>
              </div>

              {roleProblem ? (
                <p className="mt-3 text-sm font-medium text-danger" role="alert">
                  {roleProblem}
                </p>
              ) : null}
            </>
          )}
        </Card>
      </div>
    </>
  );
}

/**
 * The person's name and sign-in details.
 *
 * A separate component on purpose: `useForm` reads `initial` once, on its first
 * render, so a form that mounts before the member has loaded would start blank
 * and never catch up. Mounting it only once the member is known is what fills
 * the fields in.
 *
 * It sends only what changed, because the endpoint treats a field being present
 * as "set it to this" and an empty string as "clear it" — so submitting the
 * whole form would wipe whatever the editor left alone.
 */
function MemberDetailsForm({ member, onSaved }: { member: Member; onSaved: () => void }) {
  const [failure, setFailure] = useState('');
  const before = detailsOf(member);

  const form = useForm<Values>({
    initial: before,
    rules: {
      full_name: [required('Enter their full name.')],
      email: [email('That does not look like an email address.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (!v.phone.trim() && !v.email.trim()) {
        return {
          kind: 'required',
          message: 'Keep a phone number or an email, or they could never sign in again.',
          field: 'phone' as const,
        };
      }
      const changes = changedDetails(before, v);
      if (Object.keys(changes).length === 0) {
        setFailure('Nothing changed.');
        return;
      }
      try {
        await api.patch<Member>(`/members/${member.id}/details`, changes);
        onSaved();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS.has(fe.field));
          if (unmapped.length) {
            setFailure(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          return e.fields
            .filter((fe) => SERVER_FIELDS.has(fe.field))
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: fe.field as keyof Values,
            }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
      <Card heading="Person">
        <p className="mb-4 text-sm text-muted">
          Their name and sign-in details belong to the person, not to this organization, so a change
          follows them into any other organization they work in. Clearing a field here clears it;
          only what you change is sent.
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField field={form.field('full_name')} label="Full name" />
          <TextField
            field={form.field('phone')}
            label="Phone number"
            type="tel"
            inputMode="tel"
            hint="Empty it to clear it, as long as an email remains."
          />
          <TextField
            field={form.field('email')}
            label="Email"
            type="email"
            hint="Empty it to clear it, as long as a phone number remains."
          />
        </div>
        <p className="mt-3 text-sm text-muted">
          Signs in with {member.phone || member.email || 'nothing yet'}.
        </p>
      </Card>

      {failure ? <Banner kind="danger">{failure}</Banner> : null}

      <div className="flex gap-2">
        <Button type="submit" busy={form.submitting}>
          Save details
        </Button>
      </div>
    </form>
  );
}

/**
 * For someone who has lost their phone and their backup codes. It clears their
 * two-step sign-in and ends their sessions; they sign in with their password and
 * may set it up again. The API refuses it for an account used beyond this
 * organization, and says why, so the reason is shown as it was given.
 */
function ResetTwoFactor({ member }: { member: Member }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState(false);

  const reset = async () => {
    setBusy(true);
    setFailure('');
    try {
      await api.post(`/members/${member.id}/2fa/reset`);
      setDone(true);
      setAsking(false);
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card heading="Two-step sign-in">
      <p className="mb-3 text-sm text-muted">
        If they have lost their phone and their backup codes, reset it. They will sign in with their
        password alone and can set it up again from My account.
      </p>
      {failure ? (
        <div className="mb-3">
          <Banner kind="danger">{failure}</Banner>
        </div>
      ) : null}
      {done ? (
        <Banner kind="ok">Reset. Their sessions were ended.</Banner>
      ) : asking ? (
        <Confirm
          title={`Reset two-step sign-in for ${member.full_name}?`}
          detail="They are signed out everywhere and can sign in with just their password."
          confirmLabel="Reset"
          danger
          busy={busy}
          onConfirm={() => void reset()}
          onCancel={() => setAsking(false)}
        />
      ) : (
        <Button variant="ghost" size="sm" onPress={() => setAsking(true)}>
          Reset two-step sign-in
        </Button>
      )}
    </Card>
  );
}
