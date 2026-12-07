'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { LevelPicker, placeKindLabel, RoleAllows } from '@/components/role-where';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { email, minLength, required, useForm } from '@/lib/form';
import type { Facility, Member, Permission, Role } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { rolesAt, rolesGivenBy } from '@/lib/role-levels';
import { EVERYWHERE, grantsFrom, kindOf, newRow, rowsProblem, type RoleRow } from '@/lib/role-rows';
import { grantableRoles } from '@/lib/roles';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function MemberNewPage() {
  return (
    <Guard permissions={['member.manage']}>
      <MemberNew />
    </Guard>
  );
}

const INITIAL = { full_name: '', phone: '', email: '', password: '' };

type Values = typeof INITIAL;

const SERVER_FIELDS = new Set<string>(Object.keys(INITIAL));

/**
 * Adds a member: who they are, the level they work at, and the predefined roles of that level.
 *
 * Roles must be set here: a member added without one could sign in and do nothing. Somebody working
 * at two levels is given the second from Edit user afterwards.
 */
function MemberNew() {
  const router = useRouter();
  // A regulator has no sites, so its roles always cover the whole organization.
  const session = useSession();
  const hasSites = !session.isRegulator;
  // A station's manager adds new people, to their own sites, with the station's jobs.
  const everywhere = session.canOrgWide('member.manage');

  const [failure, setFailure] = useState('');
  const [roleProblem, setRoleProblem] = useState('');

  // The level and the roles live outside the form hook: they are not text inputs.
  const [place, setPlace] = useState<RoleRow>(() => newRow());
  const [picked, setPicked] = useState<string[]>([]);

  // Only roles that can be granted by hand. The API marks the rest
  // unassignable: field_agent and transporter come with their own profile.
  const allRoles = useResource<Role[]>(() => api.items<Role>('/roles'), [], []);
  const roles = { ...allRoles, value: rolesGivenBy(grantableRoles(allRoles.value), everywhere) };
  const facilities = useResource<Facility[]>(
    () => (hasSites ? api.all<Facility>('/facilities') : Promise.resolve([])),
    [],
    [hasSites],
  );
  const sites = everywhere
    ? facilities.value
    : facilities.value.filter((f) => session.can('member.manage', f.id));
  const catalogue = useResource<Permission[]>(() => api.items<Permission>('/permissions'), [], []);

  const level = hasSites ? kindOf(place, sites) : undefined;
  const offered = !hasSites ? roles.value : level ? rolesAt(roles.value, level) : [];
  // A role picked at another level is not carried to this one.
  const chosenRows: RoleRow[] = offered
    .filter((r) => picked.includes(r.code))
    .map((r) => ({ ...place, roleCode: r.code, places: hasSites ? place.places : [EVERYWHERE] }));
  const toggle = (code: string) =>
    setPicked((previous) =>
      previous.includes(code) ? previous.filter((c) => c !== code) : [...previous, code],
    );

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      full_name: [required('Enter their full name.')],
      password: [minLength(8, 'Use at least 8 characters.')],
      email: [email('That does not look like an email address.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      setRoleProblem('');
      if (!v.phone.trim() && !v.email.trim()) {
        return {
          kind: 'required',
          message: 'Give a phone number or an email so they can sign in.',
          field: 'phone' as const,
        };
      }
      if (hasSites && (!level || place.places.length === 0)) {
        setRoleProblem(level ? 'Tick at least one site.' : 'Choose the level they work at.');
        return;
      }
      if (chosenRows.length === 0) {
        setRoleProblem('Choose at least one role.');
        return;
      }
      const problem = rowsProblem(chosenRows, (code) => roleOf(code)?.needs_dry_mill === true);
      if (problem) {
        setRoleProblem(problem);
        return;
      }
      try {
        await api.post<Member>('/members', {
          full_name: v.full_name.trim(),
          ...(v.phone.trim() ? { phone: v.phone.trim() } : {}),
          ...(v.email.trim() ? { email: v.email.trim() } : {}),
          ...(v.password ? { password: v.password } : {}),
          roles: grantsFrom(chosenRows),
        });
        router.push('/users');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS.has(fe.field));
          if (unmapped.length) {
            setRoleProblem(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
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

  const facilityName = (id: string) => facilities.value.find((f) => f.id === id)?.name ?? '';
  const roleOf = (code: string) => roles.value.find((r) => r.code === code);

  return (
    <>
      <PageHeader
        title="Add member"
        subtitle="Someone who signs in for this organization, with the roles they hold."
      >
        <LinkButton href="/users" variant="secondary">
          ← Users
        </LinkButton>
      </PageHeader>

      <form onSubmit={form.submit} className="max-w-6xl" noValidate>
        <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_20rem]">
          <div className="flex flex-col gap-5">
            <Card>
              <StepHeading step={1} title="Who is it" />
              <p className="mb-4 mt-1 text-sm text-muted">
                Give a phone number or an email, whichever they will sign in with.{' '}
                {everywhere
                  ? 'If that person already has a Kawaa account, they are linked to this organization instead of created again.'
                  : 'It must not already have a Kawaa account: ask whoever manages the organization’s users to add such a person.'}
              </p>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="sm:col-span-2">
                  <TextField
                    field={form.field('full_name')}
                    label="Full name"
                    placeholder="Jeanne Mukamana"
                  />
                </div>
                <TextField
                  field={form.field('phone')}
                  label="Phone number"
                  type="tel"
                  placeholder="0788123456"
                />
                <TextField
                  field={form.field('email')}
                  label="Email"
                  type="email"
                  placeholder="jeanne@example.rw"
                />
                <div className="sm:col-span-2">
                  <TextField
                    field={form.field('password')}
                    label="Temporary password"
                    type="password"
                    hint={
                      everywhere
                        ? 'At least 8 characters. Leave empty only if the person already has an account.'
                        : 'At least 8 characters.'
                    }
                  />
                </div>
              </div>
            </Card>

            {hasSites ? (
              <Card>
                <StepHeading step={2} title="Where they work" />
                <p className="mt-1 mb-4 text-sm text-muted">
                  They see and do their work only at the level and sites chosen here.
                </p>
                {facilities.isLoading ? (
                  <Loading label="Loading sites…" />
                ) : (
                  <LevelPicker
                    row={place}
                    sites={sites}
                    onChange={setPlace}
                    wholeOrganization={everywhere}
                  />
                )}
              </Card>
            ) : null}

            <Card>
              <StepHeading step={hasSites ? 3 : 2} title="Their roles" />
              {roles.isLoading ? (
                <Loading label="Loading roles…" />
              ) : offered.length === 0 ? (
                <p className="mt-1 text-sm text-muted">
                  {level ? 'No role belongs to this level.' : 'Choose the level first.'}
                </p>
              ) : (
                <fieldset className="mt-3">
                  <legend className="sr-only">Roles</legend>
                  <ul className="flex flex-col gap-3">
                    {offered.map((role) => (
                      <li
                        key={role.code}
                        className="flex flex-col gap-2 rounded-field border border-line bg-brand-soft/40 p-4"
                      >
                        <label className="flex cursor-pointer items-start gap-3">
                          <input
                            type="checkbox"
                            className="mt-1 size-4 shrink-0 accent-brand"
                            checked={picked.includes(role.code)}
                            onChange={() => toggle(role.code)}
                          />
                          <span>
                            <span className="block font-semibold text-ink">{role.name}</span>
                            <span className="block text-sm text-muted">{role.description}</span>
                          </span>
                        </label>
                        <RoleAllows role={role} level={level} catalogue={catalogue.value} />
                      </li>
                    ))}
                  </ul>
                </fieldset>
              )}
              {roleProblem ? (
                <p
                  className="mt-3 text-sm font-medium whitespace-pre-line text-danger"
                  role="alert"
                >
                  {roleProblem}
                </p>
              ) : null}
            </Card>
          </div>

          <aside className="flex flex-col gap-4 lg:sticky lg:top-4">
            <Card heading="Summary">
              <dl className="flex flex-col gap-3 text-sm">
                <div>
                  <dt className="font-semibold text-muted">Name</dt>
                  <dd className="text-ink">{form.field('full_name').value.trim() || '—'}</dd>
                </div>
                <div>
                  <dt className="font-semibold text-muted">Signs in with</dt>
                  <dd className="text-ink">
                    {form.field('phone').value.trim() || form.field('email').value.trim() || '—'}
                  </dd>
                </div>
                {hasSites ? (
                  <div>
                    <dt className="font-semibold text-muted">Level</dt>
                    <dd className="text-ink">
                      {level ? placeKindLabel(level) : 'Not chosen yet'}
                      {level && level !== 'organization' ? (
                        <span className="block text-xs text-muted">
                          {place.places.map(facilityName).join(', ') || 'No site ticked'}
                        </span>
                      ) : null}
                    </dd>
                  </div>
                ) : null}
                <div>
                  <dt className="font-semibold text-muted">Roles</dt>
                  <dd>
                    {chosenRows.length === 0 ? (
                      <span className="text-ink">None chosen yet</span>
                    ) : (
                      <ul className="flex flex-col gap-1.5">
                        {chosenRows.map((r) => (
                          <li key={r.roleCode} className="font-semibold text-ink">
                            {roleOf(r.roleCode)?.name ?? r.roleCode}
                          </li>
                        ))}
                      </ul>
                    )}
                  </dd>
                </div>
              </dl>
            </Card>

            {failure ? <Banner kind="danger">{failure}</Banner> : null}

            <div className="flex gap-2">
              <Button type="submit" busy={form.submitting}>
                Add member
              </Button>
              <LinkButton href="/users" variant="ghost">
                Cancel
              </LinkButton>
            </div>
          </aside>
        </div>
      </form>
    </>
  );
}

function StepHeading({ step, title }: { step: number; title: string }) {
  return (
    <h2 className="flex items-center gap-2.5 text-base font-bold text-ink">
      <span
        aria-hidden="true"
        className="flex size-6 items-center justify-center rounded-full bg-brand text-xs font-bold text-white"
      >
        {step}
      </span>
      {title}
    </h2>
  );
}
