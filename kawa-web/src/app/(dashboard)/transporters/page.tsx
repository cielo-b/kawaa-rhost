'use client';

import Link from 'next/link';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { ServerPager } from '@/components/ui/server-pager';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { VEHICLE_TYPES, type Facility, type Page, type Transporter, labelFor } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useDebounced, useServerPage } from '@/lib/server-pages';
import { useSession } from '@/lib/session';

const FIELD =
  'rounded-field border border-line bg-white px-3 py-1.5 text-sm text-ink placeholder:text-muted/60';

export default function TransportersPage() {
  return (
    <Guard permissions={['transporter.read']}>
      <Transporters />
    </Guard>
  );
}

/**
 * Transporters carry coffee from the farms to a collection site, and loads
 * from a site on to a washing station. Some have a phone and record their own
 * pickups; for the rest an agent records them, which is what "Own login" shows.
 *
 * The server applies every filter and returns one page at a time, so the list
 * stays quick however many transporters there are.
 */
function Transporters() {
  const session = useSession();
  const canManage = session.can('transporter.manage');

  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<'' | 'active' | 'inactive'>('');
  const [vehicle, setVehicle] = useState<Transporter['vehicle_type'] | ''>('');
  const [site, setSite] = useState('');
  const [login, setLogin] = useState<'' | 'yes' | 'no'>('');

  // The search waits for a pause in typing, so the server is asked once, not per key.
  const term = useDebounced(search.trim());
  const transporters = useServerPage<Transporter>(
    (cursor, limit) =>
      api.get<Page<Transporter>>('/transporters', {
        limit,
        cursor,
        ...(term ? { search: term } : {}),
        ...(status ? { status } : {}),
        ...(vehicle ? { vehicle_type: vehicle } : {}),
        ...(site ? { facility_id: site } : {}),
        ...(login ? { has_login: login === 'yes' } : {}),
      }),
    [term, status, vehicle, site, login].join('|'),
  );
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  const sitesById = new Map(facilities.value.map((f) => [f.id, f.name]));
  const siteNames = (t: Transporter): string => {
    const names = t.assignments
      .filter((x) => !x.ended_at)
      .map((x) => sitesById.get(x.facility_id) ?? 'unknown site');
    return names.length ? names.join(', ') : 'None';
  };

  const filtering = term !== '' || status !== '' || vehicle !== '' || site !== '' || login !== '';
  const clear = () => {
    setSearch('');
    setStatus('');
    setVehicle('');
    setSite('');
    setLogin('');
  };

  return (
    <>
      <PageHeader
        title="Transporters"
        subtitle="They carry coffee from the farms to a site, and loads on to a washing station."
      >
        {canManage ? <LinkButton href="/transporters/new">Add transporter</LinkButton> : null}
      </PageHeader>

      <div className="mb-4 flex flex-wrap items-center gap-3">
        <label className="min-w-56 flex-1">
          <span className="sr-only">Search transporters</span>
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search name, code or phone…"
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
        <label>
          <span className="sr-only">Vehicle</span>
          <select
            value={vehicle}
            onChange={(e) => setVehicle(e.target.value as Transporter['vehicle_type'] | '')}
            className={`${FIELD} font-semibold`}
          >
            <option value="">Any vehicle</option>
            {VEHICLE_TYPES.map((v) => (
              <option key={v.value} value={v.value}>
                {v.label}
              </option>
            ))}
          </select>
        </label>
        <label>
          <span className="sr-only">Site</span>
          <Select
            value={site}
            onChange={setSite}
            className={`${FIELD} w-52 font-semibold`}
            placeholder="Any site"
            options={facilities.value.map((f) => ({ value: f.id, label: f.name }))}
          />
        </label>
        <label>
          <span className="sr-only">Own login</span>
          <select
            value={login}
            onChange={(e) => setLogin(e.target.value as '' | 'yes' | 'no')}
            className={`${FIELD} font-semibold`}
          >
            <option value="">With or without login</option>
            <option value="yes">Has own login</option>
            <option value="no">An agent records for them</option>
          </select>
        </label>
        {filtering ? (
          <button
            type="button"
            onClick={clear}
            className="text-sm font-semibold text-brand-dark underline"
          >
            Clear filters
          </button>
        ) : null}
      </div>

      {transporters.isLoading ? (
        <Loading label="Loading transporters…" />
      ) : transporters.error ? (
        <Banner kind="danger">{errorMessage(transporters.error)}</Banner>
      ) : transporters.items.length === 0 ? (
        filtering ? (
          <Empty
            title="No transporter matches"
            hint="Try a different search or clear the filters."
          />
        ) : (
          <Empty
            title="No transporters yet"
            hint="Add one and assign them to a site so agents can record pickups and dispatches for them."
          >
            {canManage ? <LinkButton href="/transporters/new">Add transporter</LinkButton> : null}
          </Empty>
        )
      ) : (
        <Table caption="Transporters">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Name
              </th>
              <th scope="col" className={TH}>
                Code
              </th>
              <th scope="col" className={TH}>
                Vehicle
              </th>
              <th scope="col" className={TH}>
                Phone
              </th>
              <th scope="col" className={TH}>
                Sites
              </th>
              <th scope="col" className={TH}>
                Own login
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
            {transporters.items.map((t) => (
              <tr key={t.id}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  <Link
                    href={`/transporters/view?id=${t.id}`}
                    className="underline decoration-line hover:decoration-brand"
                  >
                    {t.name}
                  </Link>
                </th>
                <td className={`${TD} font-mono text-xs text-muted`}>{t.transporter_code}</td>
                <td className={TD}>
                  {labelFor(VEHICLE_TYPES, t.vehicle_type)}
                  {t.plate_number ? <span className="text-muted"> · {t.plate_number}</span> : null}
                </td>
                <td className={`${TD} text-muted`}>{t.phone || '—'}</td>
                <td className={TD}>{siteNames(t)}</td>
                <td className={TD}>
                  {t.has_login ? (
                    <Tag kind="ok">Yes</Tag>
                  ) : (
                    <span className="text-muted">An agent records for them</span>
                  )}
                </td>
                <td className={TD}>
                  <Tag kind={t.status === 'active' ? 'ok' : 'warn'}>{t.status}</Tag>
                </td>
                <td className={`${TD} whitespace-nowrap`}>
                  <LinkButton href={`/transporters/view?id=${t.id}`} variant="ghost">
                    Statistics
                  </LinkButton>
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}

      {transporters.error ? null : (
        <ServerPager
          page={transporters.page}
          hasPrevious={transporters.hasPrevious}
          hasNext={transporters.hasNext}
          size={transporters.size}
          shown={transporters.items.length}
          busy={transporters.isLoading}
          onPrevious={transporters.previous}
          onNext={transporters.next}
          onSize={transporters.setSize}
          noun="transporters"
        />
      )}
    </>
  );
}
