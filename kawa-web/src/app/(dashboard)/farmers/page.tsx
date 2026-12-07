'use client';

import { useState } from 'react';

import Link from 'next/link';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { ServerPager } from '@/components/ui/server-pager';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { MIN_SEARCH, isTooShort, searchTerm } from '@/lib/farmers';
import {
  FARMER_STATUSES,
  labelFor,
  type Facility,
  type Page,
  type Farmer,
  type FarmerStatus,
} from '@/lib/models';
import { useDebounced, useServerPage } from '@/lib/server-pages';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function FarmersPage() {
  return (
    <Guard permissions={['farmer.read']}>
      <Farmers />
    </Guard>
  );
}

/** A status colour that matches what it means operationally. */
const TONE: Record<string, 'ok' | 'warn' | 'info' | 'danger'> = {
  active: 'ok',
  pending_verification: 'warn',
  suspended: 'danger',
  exited: 'info',
  merged: 'info',
};

/**
 * The farmers whose coffee this organization buys.
 *
 * Searching and filtering are done by the API, not here: `GET /farmers` takes
 * `search`, `status` and `facility_id`, and only returns farmers at the sites
 * the caller may read. Filtering a page of results in the browser would quietly
 * search only what had been fetched.
 *
 * Most registration happens in the Kawaa app, where the agent is standing in
 * front of the farmer with their ID and their plot. Registering from here is
 * for the office: somebody walking in, or a record being corrected after the
 * fact. The duplicate check is the same either way, because that is what keeps
 * one person from being paid as two.
 */
function Farmers() {
  const session = useSession();
  const canCreate = session.can('farmer.create');
  const canUpdate = session.can('farmer.update');
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<FarmerStatus | ''>('');
  const [site, setSite] = useState('');

  // The server applies the filters and hands over one page at a time. The search waits for a
  // pause in typing, so it asks once, not for every key, and for enough to search for.
  const term = useDebounced(searchTerm(search));
  const farmers = useServerPage<Farmer>(
    (cursor, limit) =>
      api.get<Page<Farmer>>('/farmers', {
        limit,
        cursor,
        ...(term ? { search: term } : {}),
        ...(status ? { status } : {}),
        ...(site ? { facility_id: site } : {}),
      }),
    [term, status, site].join('|'),
  );

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  // Every farmer has a home site: the column is not nullable in the API.
  const siteName = (id: string): string =>
    facilities.value.find((f) => f.id === id)?.name ?? 'Unknown site';

  /** District, sector, cell and village, as far as they were recorded. */
  const where = (f: Farmer): string =>
    [f.district, f.sector, f.cell, f.village].filter(Boolean).join(' / ') || '—';

  const filtered = term !== '' || status !== '' || site !== '';

  return (
    <>
      <PageHeader
        title="Farmers"
        subtitle="Everyone whose coffee this organization buys. Most are registered in the Kawaa app with the farmer present; this is for the office."
      >
        {canCreate ? <LinkButton href="/farmers/new">Register farmer</LinkButton> : null}
      </PageHeader>

      <div className="mb-4 flex flex-wrap items-center gap-2">
        <div className="flex-1 sm:max-w-xs">
          <label>
            <span className="sr-only">Search farmers by name, number or phone</span>
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search name, farmer number, phone…"
              aria-describedby="farmer-search-hint"
              className="w-full rounded-field border border-line bg-white px-3 py-1.5 text-sm text-ink placeholder:text-muted/60"
            />
          </label>
          {/* Always there, so that a screen reader hears the words when they appear. */}
          <p id="farmer-search-hint" className="text-xs text-muted" role="status">
            {isTooShort(search) ? `Type at least ${MIN_SEARCH} characters to search.` : ''}
          </p>
        </div>

        <label className="flex items-center gap-2">
          <span className="sr-only">Status</span>
          <select
            value={status}
            onChange={(e) => setStatus(e.target.value as FarmerStatus | '')}
            className="rounded-field border border-line bg-white px-2.5 py-1.5 text-sm font-semibold text-ink"
          >
            <option value="">Any status</option>
            {FARMER_STATUSES.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </select>
        </label>

        <label className="flex items-center gap-2">
          <span className="sr-only">Site</span>
          <Select
            value={site}
            onChange={setSite}
            className="w-52 rounded-field border border-line bg-white px-2.5 py-1.5 text-sm font-semibold text-ink"
            placeholder="Any site"
            options={facilities.value
              .filter((f) => f.type === 'collection_site')
              .map((f) => ({ value: f.id, label: f.name }))}
          />
        </label>

        {farmers.isLoading ? null : (
          <span className="text-sm text-muted" role="status">
            {farmers.items.length} {farmers.items.length === 1 ? 'farmer' : 'farmers'} on this page
          </span>
        )}
      </div>

      {farmers.isLoading ? (
        <Loading label="Loading farmers…" />
      ) : farmers.error ? (
        <Banner kind="danger">{errorMessage(farmers.error)}</Banner>
      ) : farmers.items.length === 0 ? (
        <Empty
          title={filtered ? 'Nobody matches that' : 'No farmers yet'}
          hint={
            filtered
              ? 'Try a different name, status or site.'
              : 'Field agents register farmers in the Kawaa app, with their ID and their plot. They appear here as soon as the phone syncs.'
          }
        />
      ) : (
        <Table caption="Farmers this organization buys from">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Name
              </th>
              <th scope="col" className={TH}>
                Number
              </th>
              <th scope="col" className={TH}>
                Phone
              </th>
              <th scope="col" className={TH}>
                Home site
              </th>
              <th scope="col" className={TH}>
                Where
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
            {farmers.items.map((f) => (
              <tr key={f.id}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  <Link
                    href={`/farmers/view?id=${f.id}`}
                    className="underline decoration-line hover:decoration-brand"
                  >
                    {f.full_name}
                  </Link>
                </th>
                <td className={`${TD} font-mono text-xs text-muted`}>{f.farmer_number}</td>
                <td className={`${TD} text-muted`}>{f.phone || '—'}</td>
                <td className={TD}>{siteName(f.home_facility_id)}</td>
                <td className={TD}>{where(f)}</td>
                <td className={TD}>
                  <Tag kind={TONE[f.status] ?? 'info'}>{labelFor(FARMER_STATUSES, f.status)}</Tag>
                </td>
                <td className={`${TD} text-right whitespace-nowrap`}>
                  {/* A merged record is history: it is edited through the
                      farmer it was merged into. */}
                  {canUpdate && f.status !== 'merged' ? (
                    <Link
                      href={`/farmers/edit?id=${f.id}`}
                      className="font-semibold text-brand-dark underline"
                    >
                      Edit
                    </Link>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}

      {farmers.error ? null : (
        <ServerPager
          page={farmers.page}
          hasPrevious={farmers.hasPrevious}
          hasNext={farmers.hasNext}
          size={farmers.size}
          shown={farmers.items.length}
          busy={farmers.isLoading}
          onPrevious={farmers.previous}
          onNext={farmers.next}
          onSize={farmers.setSize}
          noun="farmers"
        />
      )}
    </>
  );
}
