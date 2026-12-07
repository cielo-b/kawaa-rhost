'use client';

import { Fragment, useState } from 'react';

import { Guard } from '@/components/guards';
import { ActionMenu } from '@/components/ui/action-menu';
import { Button, LinkButton } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { AccessModal } from './access-modal';
import { EditModal } from './edit-modal';
import {
  ORGANIZATION_LEVELS,
  ORGANIZATION_TYPES,
  type Organization,
  type OrganizationActivity,
  labelFor,
} from '@/lib/models';
import {
  NO_FILTER,
  USAGE,
  type OrganizationFilter,
  daysAgo,
  filterOrganizations,
  usageOf,
} from '@/lib/organizations';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

export default function OrganizationsPage() {
  return (
    <Guard adminTier>
      <Organizations />
    </Guard>
  );
}

/** District, sector and cell, as far as they were filled in. */
function where(o: Organization): string {
  return [o.district, o.sector, o.cell].filter(Boolean).join(' / ') || '—';
}

/**
 * Every organization on the platform, and whether it is in use.
 *
 * Only a platform administrator reaches this: GET /organizations returns the
 * whole list in platform mode and just the caller's memberships otherwise.
 */
function Organizations() {
  /** The organization whose deactivation is being confirmed. */
  const [asking, setAsking] = useState<string | null>(null);
  /** The organization currently being changed, so one row at a time. */
  const [working, setWorking] = useState<string | null>(null);
  const [failure, setFailure] = useState('');
  /** The regulator whose access is being edited. */
  const [editing, setEditing] = useState<Organization | null>(null);
  /** The organization whose details are being edited. */
  const [changing, setChanging] = useState<Organization | null>(null);

  // GET /organizations is not cursor-paged; it answers with {items: [...]}.
  const organizations = useResource<Organization[]>(
    () => api.items<Organization>('/organizations'),
    [],
    [],
  );

  // Read apart from the list, which stays usable if this fails.
  const activity = useResource<OrganizationActivity[]>(
    () => api.items<OrganizationActivity>('/platform/organization-activity'),
    [],
    [],
  );
  const used = new Map(activity.value.map((a) => [a.organization_id, a]));

  const [filter, setFilter] = useState<OrganizationFilter>(NO_FILTER);
  const narrow = (patch: Partial<OrganizationFilter>) => setFilter((f) => ({ ...f, ...patch }));
  const shown = filterOrganizations(organizations.value, filter, used);
  // Only the types there are on the platform are offered.
  const types = ORGANIZATION_TYPES.filter((t) =>
    organizations.value.some((o) => o.type === t.value),
  );

  const setStatus = async (o: Organization, status: 'active' | 'suspended', reason = '') => {
    setFailure('');
    setWorking(o.id);
    try {
      await api.patch<Organization>(`/organizations/${o.id}`, {
        status,
        ...(reason.trim() ? { reason: reason.trim() } : {}),
      });
      setAsking(null);
      organizations.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setWorking(null);
    }
  };

  return (
    <>
      <PageHeader
        title="Organizations"
        subtitle="Cooperatives, washing stations, processors and exporters on the platform."
      >
        <LinkButton href="/organizations/new">Add organization</LinkButton>
      </PageHeader>

      {organizations.isLoading ? (
        <Loading label="Loading organizations…" />
      ) : organizations.error ? (
        <Banner kind="danger">{errorMessage(organizations.error)}</Banner>
      ) : organizations.value.length === 0 ? (
        <Empty
          title="No organizations yet"
          hint="Add the first cooperative and its administrator to get started."
        >
          <LinkButton href="/organizations/new">Add organization</LinkButton>
        </Empty>
      ) : (
        <>
          {failure ? (
            <div className="mb-4">
              <Banner kind="danger">{failure}</Banner>
            </div>
          ) : null}
          {activity.error ? (
            <div className="mb-4">
              <Banner kind="danger">
                Sign-ins and usage could not be loaded. {errorMessage(activity.error)}
              </Banner>
            </div>
          ) : null}
          <Filters filter={filter} types={types} onChange={narrow} />
          <div className="mb-2 flex flex-wrap items-center gap-3">
            <p className="text-sm text-muted" role="status">
              {shown.length} of {organizations.value.length} organizations
            </p>
            {shown.length !== organizations.value.length ? (
              <Button variant="ghost" size="sm" onPress={() => setFilter(NO_FILTER)}>
                Clear filters
              </Button>
            ) : null}
          </div>
          {shown.length === 0 ? (
            <Empty title="No organization matches" hint="Change or clear the filters." />
          ) : (
            <Table caption="Organizations on the platform">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Name
                  </th>
                  <th scope="col" className={TH}>
                    Code
                  </th>
                  <th scope="col" className={TH}>
                    Type
                  </th>
                  <th scope="col" className={TH}>
                    Dry mill
                  </th>
                  <th scope="col" className={TH}>
                    Level
                  </th>
                  <th scope="col" className={TH}>
                    Where
                  </th>
                  <th scope="col" className={TH}>
                    Contact
                  </th>
                  <th scope="col" className={TH}>
                    Status
                  </th>
                  <th scope="col" className={TH}>
                    Last sign-in
                  </th>
                  <th scope="col" className={TH}>
                    Usage
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((o) => (
                  <Fragment key={o.id}>
                    <tr>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {o.name}
                      </th>
                      <td className={`${TD} font-mono text-xs text-muted`}>{o.code}</td>
                      <td className={TD}>{labelFor(ORGANIZATION_TYPES, o.type)}</td>
                      <td className={TD}>
                        {o.type !== 'cooperative' ? (
                          <span className="text-muted">—</span>
                        ) : o.has_dry_mill ? (
                          <Tag kind="ok">Yes</Tag>
                        ) : (
                          'No'
                        )}
                      </td>
                      <td className={TD}>{labelFor(ORGANIZATION_LEVELS, o.level)}</td>
                      <td className={TD}>{where(o)}</td>
                      <td className={TD}>
                        {o.contact_phone || o.contact_email ? (
                          <>
                            <span className="block">{o.contact_phone || o.contact_email}</span>
                            {o.contact_name ? (
                              <span className="block text-xs text-muted">{o.contact_name}</span>
                            ) : null}
                          </>
                        ) : (
                          <span className="text-muted">—</span>
                        )}
                      </td>
                      <td className={TD}>
                        <Tag
                          kind={
                            o.status === 'active' ? 'ok' : o.status === 'closed' ? 'danger' : 'warn'
                          }
                        >
                          {o.status}
                        </Tag>
                      </td>
                      <td className={TD}>
                        <LastSignIn activity={used.get(o.id)} />
                      </td>
                      <td className={TD}>
                        <UsageCell activity={used.get(o.id)} />
                      </td>
                      <td className={`${TD} text-right`}>
                        <ActionMenu
                          label={`Actions for ${o.name}`}
                          actions={[
                            {
                              label: 'Users',
                              href: `/organizations/members?org=${encodeURIComponent(o.id)}`,
                            },
                            ...(o.status === 'closed'
                              ? []
                              : [{ label: 'Edit', onSelect: () => setChanging(o) }]),
                            ...(o.type === 'regulator' && o.status !== 'closed'
                              ? [{ label: 'Access', onSelect: () => setEditing(o) }]
                              : []),
                            ...(o.status === 'active'
                              ? [
                                  {
                                    label: 'Deactivate',
                                    danger: true,
                                    disabled: working !== null,
                                    onSelect: () => {
                                      setFailure('');
                                      setAsking(o.id);
                                    },
                                  },
                                ]
                              : o.status === 'suspended'
                                ? [
                                    {
                                      label: 'Activate',
                                      disabled: working !== null,
                                      onSelect: () => void setStatus(o, 'active'),
                                    },
                                  ]
                                : []),
                          ]}
                        />
                      </td>
                    </tr>
                    {asking === o.id ? (
                      <tr>
                        <td className={TD} colSpan={11}>
                          <Confirm
                            title={`Deactivate ${o.name}?`}
                            detail="Everyone there is signed out at once and their phones stop syncing. Nothing is deleted, and you can activate it again at any time."
                            confirmLabel="Deactivate"
                            reasonLabel="Reason (kept in the audit log)"
                            danger
                            busy={working === o.id}
                            onConfirm={(reason) => void setStatus(o, 'suspended', reason)}
                            onCancel={() => setAsking(null)}
                          />
                        </td>
                      </tr>
                    ) : null}
                  </Fragment>
                ))}
              </tbody>
            </Table>
          )}
        </>
      )}
      {changing ? (
        <EditModal
          organization={changing}
          onClose={() => setChanging(null)}
          onSaved={organizations.reload}
        />
      ) : null}
      {editing ? <AccessModal regulator={editing} onClose={() => setEditing(null)} /> : null}
    </>
  );
}

/** When somebody there last signed in, and who. A dash while it is loading or could not be read. */
function LastSignIn({ activity }: { activity: OrganizationActivity | undefined }) {
  if (!activity) return <span className="text-muted">—</span>;
  if (!activity.last_login_at) return <span className="text-muted">Never</span>;
  return (
    <>
      <span className="block whitespace-nowrap">
        {new Date(activity.last_login_at).toLocaleString()}
      </span>
      <span className="block text-xs text-muted">{activity.last_login_by}</span>
    </>
  );
}

/** Whether the client is using the system, counting stayed-in sessions and phones, not only sign-ins. */
function UsageCell({ activity }: { activity: OrganizationActivity | undefined }) {
  if (!activity) return <span className="text-muted">—</span>;
  const usage = USAGE[usageOf(activity)];
  const people = activity.active_users_30d;
  return (
    <>
      <span className="whitespace-nowrap">
        <Tag kind={usage.tone}>{usage.label}</Tag>
      </span>
      {activity.last_active_at ? (
        <span className="mt-1 block text-xs whitespace-nowrap text-muted">
          Last used: {daysAgo(activity.last_active_at)}
        </span>
      ) : null}
      <span className="block text-xs whitespace-nowrap text-muted">
        {people} {people === 1 ? 'person' : 'people'} in 30 days
      </span>
    </>
  );
}

const FIELD =
  'w-full rounded-field border border-line bg-white px-3 py-2 text-sm font-normal text-ink';

function Filters({
  filter,
  types,
  onChange,
}: {
  filter: OrganizationFilter;
  types: { value: string; label: string }[];
  onChange: (patch: Partial<OrganizationFilter>) => void;
}) {
  return (
    <div className="mb-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
      <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
        Search
        <input
          type="search"
          className={FIELD}
          placeholder="Name, code, place or contact"
          value={filter.search}
          onChange={(e) => onChange({ search: e.target.value })}
        />
      </label>
      <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
        Type
        <Select
          aria-label="Type"
          className={FIELD}
          value={filter.type}
          onChange={(type) => onChange({ type })}
          options={[{ value: '', label: 'All types' }, ...types]}
        />
      </label>
      <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
        Dry mill
        <Select
          aria-label="Dry mill"
          className={FIELD}
          value={filter.dryMill}
          onChange={(dryMill) => onChange({ dryMill: dryMill as OrganizationFilter['dryMill'] })}
          options={[
            { value: '', label: 'Any' },
            { value: 'yes', label: 'Cooperatives with a dry mill' },
            { value: 'no', label: 'Cooperatives without one' },
          ]}
        />
      </label>
      <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
        Usage
        <Select
          aria-label="Usage"
          className={FIELD}
          value={filter.usage}
          onChange={(usage) => onChange({ usage: usage as OrganizationFilter['usage'] })}
          options={[
            { value: '', label: 'Any usage' },
            ...Object.entries(USAGE).map(([value, u]) => ({ value, label: u.label })),
          ]}
        />
      </label>
      <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
        Status
        <Select
          aria-label="Status"
          className={FIELD}
          value={filter.status}
          onChange={(status) => onChange({ status })}
          options={[
            { value: '', label: 'Any status' },
            { value: 'active', label: 'Active' },
            { value: 'suspended', label: 'Suspended' },
            { value: 'closed', label: 'Closed' },
          ]}
        />
      </label>
    </div>
  );
}
