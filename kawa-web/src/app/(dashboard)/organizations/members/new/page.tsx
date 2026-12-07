'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { email, minLength, required, useForm } from '@/lib/form';
import type { Member, Organization } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

export default function AppointAdministratorPage() {
  return (
    <Guard adminTier>
      <AppointAdministrator />
    </Guard>
  );
}

const INITIAL = { full_name: '', email: '', phone: '', password: '' };

type Values = typeof INITIAL;

/** This form's names match the API's, so a server error maps straight across. */
const SERVER_FIELDS = new Set<string>(Object.keys(INITIAL));

/**
 * Appoints an administrator for one organization, from the tier above it.
 *
 * The reason this screen exists: an organization whose last administrator is
 * gone cannot appoint another, because adding a member needs `member.manage`
 * inside that organization and nobody holds it. Without this the cooperative
 * is locked out for good.
 *
 * The role is fixed by the API, the same one the first administrator gets when
 * the organization is registered: a cooperative's Org Admin, who manages its
 * users, or a regulator's administrator.
 */
function AppointAdministrator() {
  const router = useRouter();
  const organizationId = useQueryParam('org');
  const [failure, setFailure] = useState('');

  const organizations = useResource<Organization[]>(
    () => (organizationId ? api.items<Organization>('/organizations') : Promise.resolve([])),
    [],
    [organizationId],
  );
  const organization = organizations.value.find((o) => o.id === organizationId) ?? null;

  const backHref = organizationId
    ? `/organizations/members?org=${encodeURIComponent(organizationId)}`
    : '/organizations';

  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      full_name: [required('Enter their full name.')],
      email: [email('That does not look like an email address.')],
      // The API needs none at all for someone who already signs in to Kawaa.
      password: [minLength(8, 'Use at least 8 characters.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (!organizationId) {
        setFailure('No organization was named. Open this page from an organization.');
        return;
      }
      if (!v.phone.trim() && !v.email.trim()) {
        return {
          kind: 'required',
          message: 'Give a phone number or an email so they can sign in.',
          field: 'phone' as const,
        };
      }
      try {
        await api.post<Member>(
          `/organizations/${encodeURIComponent(organizationId)}/administrators`,
          {
            full_name: v.full_name.trim(),
            ...(v.phone.trim() ? { phone: v.phone.trim() } : {}),
            ...(v.email.trim() ? { email: v.email.trim() } : {}),
            ...(v.password ? { password: v.password } : { link_existing: true }),
          },
        );
        router.push(backHref);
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

  if (!organizationId) {
    return (
      <>
        <PageHeader title="Add administrator">
          <LinkButton href="/organizations" variant="ghost">
            Back to organizations
          </LinkButton>
        </PageHeader>
        <Banner kind="warn">
          No organization was named. Open this page from an organization&apos;s users.
        </Banner>
      </>
    );
  }

  return (
    <>
      <PageHeader
        title="Add administrator"
        subtitle={
          organization
            ? `Someone who will manage the users of ${organization.name} and their roles.`
            : 'Someone who will manage this organization’s users and their roles.'
        }
      >
        <LinkButton href={backHref} variant="ghost">
          Cancel
        </LinkButton>
      </PageHeader>

      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
        <Card heading="Person">
          <p className="mb-4 text-sm text-muted">
            {organization?.type === 'regulator'
              ? 'They become an administrator of this regulator, managing its people and roles.'
              : 'They become an Org Admin: they add the users and give them their roles, the Director’s included, and take no part in coffee or money work.'}{' '}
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
              placeholder="admin@coop.rw"
            />
            <TextField
              field={form.field('password')}
              label="Temporary password"
              type="password"
              hint="At least 8 characters. Leave empty if this person already signs in to Kawaa — they are then linked to this organization."
            />
          </div>
        </Card>

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Add administrator
          </Button>
          <LinkButton href={backHref} variant="ghost">
            Cancel
          </LinkButton>
        </div>
      </form>
    </>
  );
}
