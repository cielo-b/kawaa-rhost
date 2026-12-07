'use client';

import Link from 'next/link';
import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { KpiTile } from '@/components/ui/charts';
import { FacilityBadge } from '@/components/ui/facility-badge';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import type { Branch, Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { existingSites } from '@/lib/site-form';

import { AddSiteModal } from '../sites/add-site-modal';
import { EditSiteForm } from '../sites/edit-site-form';
import { SeparateStationModal } from './separate-station-modal';
import { SitesModal } from './sites-modal';

const FIELD =
  'rounded-field border border-line bg-white px-3 py-1.5 text-sm text-ink placeholder:text-muted/60';

export default function BranchesPage() {
  return (
    <Guard permissions={['facility.read']}>
      <Branches />
    </Guard>
  );
}

const UNLINKED = 'unlinked';

/**
 * The washing stations. The collection sites that feed one are opened from it.
 *
 * The API calls this a branch, and a branch is a washing station: the screen speaks only of
 * stations. What it is for is seeing which sites feed which station, and which feed none, since a
 * station's staff see only the sites linked to it.
 */
function Branches() {
  const session = useSession();
  const canManage = session.can('facility.manage');
  const [search, setSearch] = useState('');
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<Facility | null>(null);
  const [separating, setSeparating] = useState<Facility | null>(null);
  /** Whose sites are open: a station id, `UNLINKED` for the sites with no station, or none. */
  const [viewing, setViewing] = useState<string | null>(null);
  /** The sites that could not be put at the station just added. */
  const [notAdded, setNotAdded] = useState<{ id: string; names: string } | null>(null);
  /** The branch a new collection site is being added to. */
  const [addingTo, setAddingTo] = useState<string | null>(null);

  const branches = useResource<Branch[]>(() => api.items<Branch>('/branches'), [], []);
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  const all = facilities.value;
  // One entry for each washing station. What feeds it is whatever else is recorded with it.
  const stations = all
    .filter((f) => f.type === 'washing_station')
    .map((station) => {
      const together = station.branch_id
        ? all.filter((f) => f.branch_id === station.branch_id)
        : [];
      return {
        station,
        sites: together.filter((f) => f.type !== 'washing_station'),
        sharedWith: together
          .filter((f) => f.type === 'washing_station' && f.id !== station.id)
          .map((f) => f.name)
          .join(' and '),
      };
    });

  const stationBranches = new Set(stations.map((g) => g.station.branch_id).filter(Boolean));
  const unlinked = all.filter(
    (f) => f.type === 'collection_site' && !(f.branch_id && stationBranches.has(f.branch_id)),
  );

  const q = search.trim().toLowerCase();
  const shown = q
    ? stations.filter((g) =>
        [g.station, ...g.sites]
          .flatMap((f) => [f.name, f.code])
          .some((t) => t.toLowerCase().includes(q)),
      )
    : stations;

  const viewed = stations.find((g) => g.station.id === viewing);
  const saved = () => {
    setEditing(null);
    setSeparating(null);
    facilities.reload();
    branches.reload();
  };

  const add = canManage ? (
    <Button onPress={() => setAdding(true)}>Add washing station</Button>
  ) : null;

  return (
    <>
      <PageHeader
        title="Washing stations"
        subtitle="Open a station's sites to see what feeds it. Its staff see those sites."
      >
        {add}
      </PageHeader>

      {adding ? (
        <AddSiteModal
          kind="washing_station"
          sites={facilities.value}
          onClose={() => setAdding(false)}
          onSaved={(created, missed) => {
            setAdding(false);
            // Its sites open next, which is where new ones are added.
            setViewing(created.id);
            setNotAdded(missed.length > 0 ? { id: created.id, names: missed.join(', ') } : null);
            facilities.reload();
            branches.reload();
          }}
        />
      ) : null}

      {branches.isLoading || facilities.isLoading ? (
        <Loading label="Loading washing stations…" />
      ) : branches.error ? (
        <Banner kind="danger">{errorMessage(branches.error)}</Banner>
      ) : stations.length === 0 && unlinked.length === 0 ? (
        <Empty title="No washing station yet" hint="Add one, then add the sites that feed it.">
          {add}
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <div className="grid gap-4 sm:grid-cols-3">
            <KpiTile label="Washing stations" value={stations.length} />
            <KpiTile
              label="Collection sites"
              value={facilities.value.filter((f) => f.type === 'collection_site').length}
            />
            <KpiTile
              label="Sites with no station"
              value={unlinked.length}
              tone={unlinked.length > 0 ? 'warn' : 'ink'}
            />
          </div>

          {unlinked.length > 0 ? (
            <div className="flex flex-wrap items-center gap-3">
              <p className="text-sm font-medium text-warn">
                {unlinked.length}{' '}
                {unlinked.length === 1 ? 'collection site has' : 'collection sites have'} no
                station.
              </p>
              <Button variant="secondary" size="sm" onPress={() => setViewing(UNLINKED)}>
                View them
              </Button>
            </div>
          ) : null}

          <label className="block">
            <span className="sr-only">Search stations and sites</span>
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search a station or a site…"
              className={`${FIELD} w-full`}
            />
          </label>

          {shown.length === 0 ? (
            <Empty title="Nothing matches" hint="Try a different search." />
          ) : null}

          <div className="grid gap-5 xl:grid-cols-2">
            {shown.map(({ station, sites, sharedWith }) => (
              <Card key={station.id}>
                <div className="flex items-start gap-3">
                  <FacilityBadge type="washing_station" size="sm" />
                  <div className="min-w-0 flex-1">
                    <h2 className="text-base font-bold text-ink">{station.name}</h2>
                    <p className="font-mono text-sm text-muted">{station.code}</p>
                  </div>
                  {station.status !== 'active' ? <Tag kind="warn">inactive</Tag> : null}
                  {station.branch_id ? (
                    <Link
                      href={`/branches/view?id=${station.branch_id}`}
                      className="shrink-0 text-sm font-semibold text-brand-dark underline"
                    >
                      Statistics<span className="sr-only"> of {station.name}</span>
                    </Link>
                  ) : null}
                </div>

                {sharedWith ? (
                  <div className="mt-3 flex flex-wrap items-center gap-3">
                    <p className="text-sm font-medium text-warn">
                      Shares its sites and statistics with {sharedWith}.
                    </p>
                    {canManage ? (
                      <Button variant="secondary" size="sm" onPress={() => setSeparating(station)}>
                        Separate<span className="sr-only"> {station.name}</span>
                      </Button>
                    ) : null}
                  </div>
                ) : null}

                <div className="mt-3 flex items-center justify-between gap-3 border-t border-line/60 pt-3">
                  <p className="text-sm text-muted">
                    {sites.length === 0
                      ? 'No collection site feeds this station yet.'
                      : `${sites.length} ${sites.length === 1 ? 'site' : 'sites'}`}
                  </p>
                  <div className="flex shrink-0 gap-2">
                    {canManage ? (
                      <Button variant="secondary" size="sm" onPress={() => setEditing(station)}>
                        Edit<span className="sr-only"> {station.name}</span>
                      </Button>
                    ) : null}
                    {sites.length > 0 || (canManage && station.branch_id) ? (
                      <Button variant="secondary" size="sm" onPress={() => setViewing(station.id)}>
                        View sites<span className="sr-only"> of {station.name}</span>
                      </Button>
                    ) : null}
                  </div>
                </div>
              </Card>
            ))}
          </div>
        </div>
      )}

      {editing ? (
        <Modal label={`Edit ${editing.name}`} onClose={() => setEditing(null)}>
          <ModalBody title={`Edit ${editing.name}`}>
            <EditSiteForm
              site={editing}
              stations={[]}
              onCancel={() => setEditing(null)}
              onSaved={saved}
            />
          </ModalBody>
        </Modal>
      ) : null}

      {separating ? (
        <SeparateStationModal
          station={separating}
          others={stations.find((g) => g.station.id === separating.id)?.sharedWith ?? ''}
          onClose={() => setSeparating(null)}
          onSaved={saved}
        />
      ) : null}

      {viewing === UNLINKED ? (
        <SitesModal
          title="Collection sites with no station"
          hint="No station's staff see these. Open each one with Edit and choose the station it feeds."
          places={unlinked}
          canManage={canManage}
          onClose={() => setViewing(null)}
        />
      ) : viewed ? (
        <SitesModal
          title={`Sites of ${viewed.station.name}`}
          hint={
            notAdded?.id === viewed.station.id
              ? `The station was added, but these sites were not: ${notAdded.names}. Choose them below to try again.`
              : viewed.sharedWith
                ? `Shared with ${viewed.sharedWith}: a change here applies to both.`
                : undefined
          }
          places={viewed.sites}
          canManage={canManage}
          feeding={
            viewed.station.branch_id
              ? {
                  branchId: viewed.station.branch_id,
                  existing: existingSites(all, viewed.station.branch_id),
                  onAdd:
                    viewed.station.status === 'active'
                      ? () => setAddingTo(viewed.station.branch_id ?? null)
                      : undefined,
                  onChanged: facilities.reload,
                }
              : undefined
          }
          onClose={() => setViewing(null)}
        />
      ) : null}

      {addingTo ? (
        <AddSiteModal
          kind="collection_site"
          sites={all}
          branchId={addingTo}
          onClose={() => setAddingTo(null)}
          onSaved={() => {
            setAddingTo(null);
            facilities.reload();
          }}
        />
      ) : null}
    </>
  );
}
