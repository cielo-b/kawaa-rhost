'use client';

import Link from 'next/link';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { SESSION_STATUSES, labelFor, type Session } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { seasonDates, seasonTone } from '@/lib/seasons';
import { useSession } from '@/lib/session';

/**
 * The permissions the API accepts on GET /sessions. A site manager needs to
 * know which season their site is in, so this is wider than pricing.
 */
const READ = [
  'pricing.view',
  'session.create',
  'session.open',
  'session.close',
  'collection.create',
];

export default function SeasonsPage() {
  return (
    <Guard permissions={READ}>
      <Seasons />
    </Guard>
  );
}

/**
 * The buying seasons. The API calls these *sessions*; the screens say "season",
 * which is the word the cooperatives and the field app use.
 *
 * A season is what makes coffee buyable: deliveries are recorded against one,
 * prices are set per season, and a site buys coffee only while it is open in
 * one. Several can run at once — a cooperative may buy cherry and parchment in
 * parallel — so this is a list, not a single current season.
 */
function Seasons() {
  const session = useSession();
  const canCreate = session.can('session.create');

  const seasons = useResource<Session[]>(() => api.items<Session>('/sessions'), [], []);

  /** How many of a season's sites are buying coffee right now. */
  const openSites = (s: Session) => s.sites.filter((site) => site.status === 'open').length;

  return (
    <>
      <PageHeader
        title="Buying seasons"
        subtitle="A season is what makes coffee buyable: it holds the prices, and a site buys only while it is open in one."
      >
        {canCreate ? <LinkButton href="/seasons/new">New season</LinkButton> : null}
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : seasons.value.length === 0 ? (
        <Empty
          title="No season yet"
          hint="Create a season, add the collection sites buying in it, set a price for every grade, and open it. Until a season is open no delivery can be recorded."
        >
          {canCreate ? <LinkButton href="/seasons/new">New season</LinkButton> : null}
        </Empty>
      ) : (
        <Table caption="Buying seasons">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Season
              </th>
              <th scope="col" className={TH}>
                Code
              </th>
              <th scope="col" className={TH}>
                Dates
              </th>
              <th scope="col" className={TH}>
                Status
              </th>
              <th scope="col" className={TH}>
                Sites
              </th>
              <th scope="col" className={TH}>
                Currency
              </th>
              <th scope="col" className={TH}>
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {seasons.value.map((s) => (
              <tr key={s.id}>
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {s.name}
                  {s.reopen_count > 0 ? (
                    <span className="ml-2 text-xs font-normal text-muted">
                      reopened {s.reopen_count}×
                    </span>
                  ) : null}
                </th>
                <td className={`${TD} font-mono text-xs text-muted`}>{s.code}</td>
                <td className={`${TD} whitespace-nowrap`}>{seasonDates(s)}</td>
                <td className={TD}>
                  <Tag kind={seasonTone(s.status)}>{labelFor(SESSION_STATUSES, s.status)}</Tag>
                </td>
                <td className={TD}>
                  {s.sites.length === 0 ? (
                    <span className="text-warn">None yet</span>
                  ) : (
                    `${openSites(s)} open of ${s.sites.length}`
                  )}
                </td>
                <td className={TD}>{s.currency}</td>
                <td className={`${TD} text-right whitespace-nowrap`}>
                  <Link
                    href={`/seasons/stats?id=${s.id}`}
                    className="mr-4 font-semibold text-brand-dark underline"
                  >
                    Statistics
                  </Link>
                  <Link
                    href={`/seasons/detail?id=${s.id}`}
                    className="font-semibold text-brand-dark underline"
                  >
                    {/* The detail screen is where a season is edited, its sites
                        opened and closed, and its history read. */}
                    {canCreate && (s.status === 'draft' || s.status === 'open')
                      ? 'Open & edit'
                      : 'Open'}
                  </Link>
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </>
  );
}
