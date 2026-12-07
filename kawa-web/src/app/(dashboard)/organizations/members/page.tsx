'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import type { Member, Organization } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

export default function OrganizationMembersPage() {
  return (
    <Guard adminTier>
      <OrganizationMembers />
    </Guard>
  );
}

/**
 * The people who can sign in for one organization, read by an administrator
 * above it.
 *
 * Almost read-only. An admin above an organization may see who belongs to it
 * and what they hold, and may appoint an administrator — because an
 * organization that has lost its last one cannot appoint another itself.
 * Everything else about its people is the organization's own job, on /members.
 *
 * The organization is a query parameter rather than a path segment because the
 * dashboard is a static export: a `[id]` route would need every id at build
 * time, and these are created long afterwards.
 */
function OrganizationMembers() {
  const organizationId = useQueryParam('org');

  const members = useResource<Member[]>(
    () =>
      organizationId
        ? api.all<Member>(`/organizations/${organizationId}/members`)
        : Promise.resolve([]),
    [],
    [organizationId],
  );

  // The name, so the heading says more than a uuid. The list this came from is
  // already loaded for a platform administrator, and cheap to read again.
  const organizations = useResource<Organization[]>(
    () => (organizationId ? api.items<Organization>('/organizations') : Promise.resolve([])),
    [],
    [organizationId],
  );
  const organization = organizations.value.find((o) => o.id === organizationId) ?? null;

  const addHref = `/organizations/members/new?org=${encodeURIComponent(organizationId ?? '')}`;

  if (!organizationId) {
    return (
      <>
        <PageHeader title="Users">
          <LinkButton href="/organizations" variant="ghost">
            Back to organizations
          </LinkButton>
        </PageHeader>
        <Banner kind="warn">
          No organization was named. Open this page from the Users link on an organization.
        </Banner>
      </>
    );
  }

  return (
    <>
      <PageHeader
        title={organization ? `Users of ${organization.name}` : 'Users'}
        subtitle="Who can sign in for this organization, and what each of them holds. You can appoint an administrator; the rest of its people are added by the organization itself."
      >
        <LinkButton href={addHref}>Add administrator</LinkButton>
        <LinkButton href="/organizations" variant="ghost">
          Back to organizations
        </LinkButton>
      </PageHeader>

      {members.isLoading ? (
        <Loading label="Loading users…" />
      ) : members.error ? (
        <Banner kind="danger">{errorMessage(members.error)}</Banner>
      ) : members.value.length === 0 ? (
        <Empty
          title="No users yet"
          hint="Nobody can sign in for this organization, so nobody there can set it up or add anyone. Appointing an administrator is how to get it going again."
        >
          <LinkButton href={addHref}>Add administrator</LinkButton>
        </Empty>
      ) : (
        <>
          <Table caption="Users of this organization">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Name
                </th>
                <th scope="col" className={TH}>
                  Signs in with
                </th>
                <th scope="col" className={TH}>
                  Roles
                </th>
                <th scope="col" className={TH}>
                  Status
                </th>
              </tr>
            </thead>
            <tbody>
              {members.value.map((m) => (
                <tr key={m.id}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {m.full_name}
                  </th>
                  <td className={TD}>
                    {m.email || m.phone ? (
                      <>
                        {m.email ? <span className="block text-ink">{m.email}</span> : null}
                        {m.phone ? (
                          <span className="block text-xs text-muted">{m.phone}</span>
                        ) : null}
                      </>
                    ) : (
                      <span className="text-muted">—</span>
                    )}
                  </td>
                  <td className={TD}>
                    <span className="flex flex-wrap gap-1.5">
                      {m.roles.map((r) => (
                        <Tag key={`${r.role_id}${r.facility_id ?? ''}`} kind="info">
                          {r.name}
                          {r.facility_id ? ` · ${r.facility_name ?? 'one site'}` : ''}
                        </Tag>
                      ))}
                      {m.roles.length === 0 ? <span className="text-muted">No role</span> : null}
                    </span>
                  </td>
                  <td className={TD}>
                    <Tag kind={m.status === 'active' ? 'ok' : 'warn'}>{m.status}</Tag>
                  </td>
                </tr>
              ))}
            </tbody>
          </Table>
        </>
      )}
    </>
  );
}
