'use client';

import Link from 'next/link';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { KpiTile } from '@/components/ui/charts';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { FacilityBadge } from '@/components/ui/facility-badge';
import { api } from '@/lib/api';
import type { Branch, Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { setQueryParam, useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

import { AddSiteModal } from './add-site-modal';

export default function SitesPage() {
  return (
    <Guard permissions={['facility.read']}>
      <Facilities />
    </Guard>
  );
}

const FIELD =
  'rounded-field border border-line bg-white px-3 py-1.5 text-sm text-ink placeholder:text-muted/60';

/**
 * The organization's collection sites. Washing stations and dry mills have pages of their own.
 * Sessions open at a site, prices are set per site, and agents are assigned to them.
 */
function Facilities() {
  const session = useSession();
  const canManage = session.can('facility.manage');
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<'' | 'active' | 'inactive'>('');

  const adding = useQueryParam('add') !== null;

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const branches = useResource<Branch[]>(() => api.items<Branch>('/branches'), [], []);
  const branchesById = new Map(branches.value.map((b) => [b.id, b.name]));

  const all = facilities.value.filter((f) => f.type === 'collection_site');
  const q = search.trim().toLowerCase();
  const shown = all.filter(
    (f) =>
      (!status || f.status === status) &&
      (!q ||
        [f.name, f.code, f.admin_area ?? '', branchesById.get(f.branch_id ?? '') ?? ''].some((t) =>
          t.toLowerCase().includes(q),
        )),
  );

  return (
    <>
      <PageHeader title="Collection sites" subtitle="Where farmers bring their cherry.">
        {canManage ? <Button onPress={() => setQueryParam('add', '1')}>Add site</Button> : null}
      </PageHeader>

      {canManage && adding && !facilities.isLoading ? (
        <AddSiteModal
          kind="collection_site"
          sites={facilities.value}
          onClose={() => setQueryParam('add', null)}
          onSaved={() => {
            setQueryParam('add', null);
            facilities.reload();
            branches.reload();
          }}
        />
      ) : null}

      {facilities.isLoading ? (
        <Loading label="Loading sites…" />
      ) : facilities.error ? (
        <Banner kind="danger">{errorMessage(facilities.error)}</Banner>
      ) : all.length === 0 ? (
        <Empty
          title="No collection site yet"
          hint="Add the first collection site so a buying season can be opened and agents can be assigned to it."
        >
          {canManage ? <Button onPress={() => setQueryParam('add', '1')}>Add site</Button> : null}
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <div className="grid gap-4 sm:grid-cols-3">
            <KpiTile label="Collection sites" value={all.length} />
            <KpiTile
              label="With no washing station"
              value={all.filter((f) => !f.branch_id).length}
              tone={all.some((f) => !f.branch_id) ? 'warn' : 'ink'}
            />
            <KpiTile
              label="Inactive"
              value={all.filter((f) => f.status !== 'active').length}
              tone={all.some((f) => f.status !== 'active') ? 'warn' : 'ink'}
            />
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <label className="min-w-56 flex-1">
              <span className="sr-only">Search sites</span>
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search name, code, branch, area…"
                className={`${FIELD} w-full`}
              />
            </label>
            <label>
              <span className="sr-only">Status</span>
              <select
                value={status}
                onChange={(e) => setStatus(e.target.value as '' | 'active' | 'inactive')}
                className={`${FIELD} font-semibold`}
              >
                <option value="">Any status</option>
                <option value="active">Active</option>
                <option value="inactive">Inactive</option>
              </select>
            </label>
            <span className="text-sm text-muted" role="status">
              {shown.length} {shown.length === 1 ? 'site' : 'sites'}
            </span>
          </div>

          {shown.length === 0 ? (
            <Empty title="No site matches" hint="Try a different search or clear the filters." />
          ) : (
            <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((f) => {
                return (
                  <li
                    key={f.id}
                    className="flex flex-col gap-3 rounded-card border border-line bg-white p-4 shadow-sm transition hover:border-brand"
                  >
                    <div className="flex items-start gap-3">
                      <FacilityBadge type={f.type} />
                      <div className="min-w-0 flex-1">
                        <Link
                          href={`/sites/view?id=${f.id}`}
                          className="block truncate font-bold text-ink hover:underline"
                        >
                          {f.name}
                        </Link>
                        <p className="text-sm text-muted">
                          <span className="font-mono text-xs">{f.code}</span>
                        </p>
                      </div>
                      <Tag kind={f.status === 'active' ? 'ok' : 'warn'}>{f.status}</Tag>
                    </div>

                    <dl className="grid grid-cols-2 gap-2 text-sm">
                      <div>
                        <dt className="text-xs font-semibold text-muted uppercase">
                          Washing station
                        </dt>
                        <dd className="truncate text-ink">
                          {f.branch_id ? (branchesById.get(f.branch_id) ?? 'Unknown branch') : '—'}
                        </dd>
                      </div>
                      <div>
                        <dt className="text-xs font-semibold text-muted uppercase">Area</dt>
                        <dd className="truncate text-ink">{f.admin_area || '—'}</dd>
                      </div>
                    </dl>

                    <div className="mt-auto flex items-center gap-4 border-t border-line/60 pt-3 text-sm">
                      <Link
                        href={`/sites/view?id=${f.id}`}
                        className="font-semibold text-brand-dark underline"
                      >
                        Statistics
                      </Link>
                      {canManage ? (
                        <Link
                          href={`/sites/edit?id=${f.id}`}
                          className="font-semibold text-brand-dark underline"
                        >
                          Edit
                        </Link>
                      ) : null}
                      {f.location ? (
                        <span className="ml-auto font-mono text-xs text-muted">
                          {f.location.lat.toFixed(3)}, {f.location.lng.toFixed(3)}
                        </span>
                      ) : null}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}
    </>
  );
}
