'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, PageHeader } from '@/components/ui/layout';
import { creatableLevelOptions } from '@/lib/admin';
import { api } from '@/lib/api';
import { email, minLength, required, useForm } from '@/lib/form';
import { ADMIN_LEVELS, type Admin, labelFor } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useSession } from '@/lib/session';

export default function AdminNewPage() {
  return (
    <Guard systemAdmin>
      <AdminNew />
    </Guard>
  );
}

const INITIAL = {
  level: 'national',
  full_name: '',
  email: '',
  phone: '',
  password: '',
};

type Values = typeof INITIAL;

/** The API nests the login under `user`, which this form keeps flat. */
const SERVER_FIELDS: Record<string, keyof Values> = {
  level: 'level',
  'user.full_name': 'full_name',
  'user.email': 'email',
  'user.phone': 'phone',
  'user.password': 'password',
};

/**
 * Adds an administrator above cooperative level, and the login they will use.
 *
 * Which levels may be chosen comes from `creatable_admin_levels` on /me, so the
 * policy of who may create whom stays on the server. The same goes for which
 * countries are offered: a country administrator sees only their own.
 */
function AdminNew() {
  const session = useSession();
  const router = useRouter();
  const [failure, setFailure] = useState('');

  /** Only the tiers this user may appoint, named as the API names them. */
  const levelOptions = creatableLevelOptions(session.creatableAdminLevels);

  const form = useForm<Values>({
    initial: {
      ...INITIAL,
      // One choice is no choice: preselect it rather than make them pick.
      level: levelOptions.length === 1 ? (levelOptions[0]?.value ?? 'national') : INITIAL.level,
    },
    rules: {
      level: [required('Choose which level they administer.')],
      full_name: [required('Enter their full name.')],
      email: [email('That does not look like an email address.')],
      password: [required('Set a temporary password.'), minLength(8, 'Use at least 8 characters.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (!v.phone.trim() && !v.email.trim()) {
        return {
          kind: 'required',
          message: 'Give a phone number or an email so they can sign in.',
          field: 'phone' as const,
        };
      }
      try {
        await api.post<Admin>('/admins', {
          level: v.level,
          user: {
            full_name: v.full_name.trim(),
            ...(v.password ? { password: v.password } : {}),
            ...(v.phone.trim() ? { phone: v.phone.trim() } : {}),
            ...(v.email.trim() ? { email: v.email.trim() } : {}),
          },
        });
        router.push('/admins');
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          const unmapped = e.fields.filter((fe) => !SERVER_FIELDS[fe.field]);
          if (unmapped.length) {
            setFailure(unmapped.map((fe) => `${fe.field}: ${fe.message}`).join('\n'));
          }
          return e.fields
            .filter((fe) => SERVER_FIELDS[fe.field])
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: SERVER_FIELDS[fe.field]!,
            }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const level = form.values.level;

  if (levelOptions.length === 0) {
    return (
      <>
        <PageHeader title="Add administrator" />
        <Banner kind="warn">
          Your account cannot create administrators. Ask a system administrator to add them.
        </Banner>
      </>
    );
  }

  return (
    <>
      <PageHeader
        title="Add administrator"
        subtitle="Someone who runs the platform, or who onboards and supports the cooperatives."
      />

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="Level">
          <p className="mb-4 text-sm text-muted">
            A national administrator registers cooperatives and washing stations and appoints each
            one&apos;s director. A system administrator can do that too, and is the only tier that
            can appoint administrators.
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            {levelOptions.length > 1 ? (
              <SelectField field={form.field('level')} label="Level" options={levelOptions} />
            ) : (
              <div className="flex flex-col gap-1.5">
                <span className="text-sm font-semibold text-ink">Level</span>
                <p className="rounded-field border border-line bg-brand-soft/40 px-3 py-2.5 text-[15px] text-ink">
                  {labelFor(ADMIN_LEVELS, level)}
                </p>
              </div>
            )}
          </div>
        </Card>

        <Card heading="Person">
          <p className="mb-4 text-sm text-muted">
            Give an email or a phone number — whichever they will sign in with.
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField
              field={form.field('full_name')}
              label="Full name"
              placeholder="Jeanne Mukamana"
            />
            <TextField
              field={form.field('phone')}
              label="Phone number"
              type="tel"
              inputMode="tel"
              placeholder="0788123456"
            />
            <TextField
              field={form.field('email')}
              label="Email"
              type="email"
              placeholder="jeanne@kawaa.rw"
            />
            <TextField
              field={form.field('password')}
              label="Temporary password"
              type="password"
              hint="At least 12 characters. Leave empty if this person already signs in to Kawaa — naming them just sets their tier."
            />
          </div>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Add administrator
          </Button>
          <LinkButton href="/admins" variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
