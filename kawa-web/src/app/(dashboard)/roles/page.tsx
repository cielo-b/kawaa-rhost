'use client';

import { Fragment, useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import type { Permission, Role } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { groupByModule, roleMatches, whyNotAssignable } from '@/lib/roles';
import { useSession } from '@/lib/session';

export default function RolesPage() {
  return (
    <Guard permissions={['role.read']}>
      <Roles />
    </Guard>
  );
}

/**
 * Every role this organization can use, and what each one allows.
 *
 * A table that opens, rather than a page of cards: Director alone holds 47
 * permissions, so showing every permission of every role at once was a wall of
 * text nobody could scan or compare. The row carries what a reader needs to
 * pick a role out — its name, how much it can do, and which areas it touches —
 * and the detail is one click away.
 */
function Roles() {
  const session = useSession();
  const canManage = session.can('role.manage');

  const [search, setSearch] = useState('');
  /** The role whose permissions are open. One at a time keeps the page short. */
  const [open, setOpen] = useState<string | null>(null);
  const [asking, setAsking] = useState<string | null>(null);
  const [working, setWorking] = useState<string | null>(null);
  const [failure, setFailure] = useState('');

  const roles = useResource<Role[]>(() => api.items<Role>('/roles'), [], []);
  const permissions = useResource<Permission[]>(
    () => api.items<Permission>('/permissions'),
    [],
    [],
  );

  const needle = search.trim().toLowerCase();
  const shown = needle
    ? roles.value.filter((r) => roleMatches(r, permissions.value, needle))
    : roles.value;

  const loading = roles.isLoading || permissions.isLoading;
  const error = roles.error ?? permissions.error;

  const remove = async (id: string) => {
    setFailure('');
    setWorking(id);
    try {
      await api.delete(`/roles/${id}`);
      setAsking(null);
      roles.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setWorking(null);
    }
  };

  const columns = 4;

  return (
    <>
      <PageHeader
        title="Roles and permissions"
        subtitle="Screens and the API both check permissions, never role names, so a role's permissions are the whole of what it means."
      >
        {canManage ? <LinkButton href="/roles/new">Define a role</LinkButton> : null}
      </PageHeader>

      {loading ? (
        <Loading label="Loading roles…" />
      ) : error ? (
        <Banner kind="danger">{errorMessage(error)}</Banner>
      ) : (
        <>
          {failure ? (
            <div className="mb-4">
              <Banner kind="danger">{failure}</Banner>
            </div>
          ) : null}

          <div className="mb-4 flex flex-wrap items-center gap-2">
            <label className="flex-1 sm:max-w-xs">
              <span className="sr-only">Search roles and permissions</span>
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search a role, or what it can do…"
                className="w-full rounded-field border border-line bg-white px-3 py-1.5 text-sm text-ink placeholder:text-muted/60"
              />
            </label>
            <span className="text-sm text-muted" role="status">
              {shown.length} of {roles.value.length}
            </span>
          </div>

          {shown.length === 0 ? (
            <Banner kind="info">No role matches that.</Banner>
          ) : (
            <Table caption="Roles available to this organization">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Role
                  </th>
                  <th scope="col" className={TH}>
                    Allows
                  </th>
                  <th scope="col" className={TH}>
                    Areas
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((role) => {
                  const groups = groupByModule(role.permissions, permissions.value, session.can);
                  const reason = whyNotAssignable(role);
                  const isOpen = open === role.id;
                  return (
                    <Fragment key={role.id}>
                      <tr>
                        <th scope="row" className={`${TD} w-[34%] align-top`}>
                          <span className="block font-semibold text-ink">{role.name}</span>
                          <span className="block font-mono text-xs text-muted">{role.code}</span>
                          {role.description ? (
                            <span className="mt-0.5 block text-xs text-muted">
                              {role.description}
                            </span>
                          ) : null}
                        </th>

                        <td className={`${TD} align-top whitespace-nowrap`}>
                          <span className="text-sm text-ink">
                            {role.permissions.length}{' '}
                            {role.permissions.length === 1 ? 'permission' : 'permissions'}
                          </span>
                          <span className="mt-1 flex flex-wrap gap-1">
                            {role.system ? null : <Tag kind="ok">Yours</Tag>}
                            {reason ? <Tag kind="warn">Not granted by hand</Tag> : null}
                          </span>
                        </td>

                        {/* The areas it touches: enough to tell two roles apart
                            without opening either. */}
                        <td className={`${TD} align-top`}>
                          <span className="flex flex-wrap gap-1">
                            {groups.length === 0 ? (
                              <span className="text-sm text-muted">Nothing</span>
                            ) : (
                              groups.map((g) => (
                                <span
                                  key={g.module}
                                  className="rounded-full bg-brand-soft/70 px-2 py-0.5 text-xs font-medium text-brand-dark"
                                >
                                  {g.module}
                                  <span className="ml-1 text-brand-dark/60">
                                    {g.permissions.length}
                                  </span>
                                </span>
                              ))
                            )}
                          </span>
                        </td>

                        <td className={`${TD} align-top text-right whitespace-nowrap`}>
                          <span className="inline-flex items-center gap-1">
                            {groups.length === 0 ? null : (
                              <Button
                                variant="ghost"
                                size="sm"
                                onPress={() => setOpen(isOpen ? null : role.id)}
                              >
                                {isOpen ? 'Hide' : 'Show'}
                              </Button>
                            )}
                            {canManage && !role.system ? (
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={working !== null}
                                onPress={() => {
                                  setFailure('');
                                  setAsking(role.id);
                                }}
                              >
                                Remove
                              </Button>
                            ) : null}
                          </span>
                        </td>
                      </tr>

                      {isOpen ? (
                        <tr>
                          <td className={`${TD} bg-brand-soft/20`} colSpan={columns}>
                            {reason ? <p className="mb-3 text-sm text-muted">{reason}</p> : null}
                            <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2">
                              {groups.map((group) => (
                                <div key={group.module}>
                                  <dt className="mb-1 text-[11px] font-semibold tracking-widest text-muted uppercase">
                                    {group.module}
                                  </dt>
                                  <dd className="flex flex-col gap-0.5">
                                    {group.permissions.map((permission) => (
                                      <span key={permission.code} className="text-sm text-ink">
                                        {permission.description}
                                        {permission.held ? (
                                          <span
                                            className="ml-1.5 text-xs font-semibold text-ok"
                                            title="You hold this permission, so you may grant this role"
                                          >
                                            ✓ yours
                                          </span>
                                        ) : null}
                                        <span className="ml-1.5 font-mono text-[11px] text-muted/80">
                                          {permission.code}
                                        </span>
                                      </span>
                                    ))}
                                  </dd>
                                </div>
                              ))}
                            </dl>
                          </td>
                        </tr>
                      ) : null}

                      {asking === role.id ? (
                        <tr>
                          <td className={TD} colSpan={columns}>
                            <Confirm
                              title={`Remove ${role.name}?`}
                              detail="Only possible while nobody holds it. Take it off anyone who does first, on their user page."
                              confirmLabel="Remove"
                              danger
                              busy={working === role.id}
                              onConfirm={() => void remove(role.id)}
                              onCancel={() => setAsking(null)}
                            />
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
    </>
  );
}
