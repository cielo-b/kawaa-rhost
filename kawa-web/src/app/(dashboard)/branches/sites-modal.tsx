'use client';

import Link from 'next/link';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { FacilityBadge } from '@/components/ui/facility-badge';
import { Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { FACILITY_TYPES, labelFor, type Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { NO_BRANCH } from '@/lib/site-form';

/** What it takes to change which sites feed a station. */
export interface Feeding {
  branchId: string;
  /** The collection sites not feeding this station; `from` names the station one feeds now. */
  existing: { site: Facility; from: string }[];
  /** Opens the form for a new site; left out where none can be added. */
  onAdd?: () => void;
  onChanged: () => void;
}

/**
 * Some sites, over the list of stations. Given `feeding`, somebody who manages sites can add one to
 * the station or take one off it. Taking one off keeps the site and its records.
 */
export function SitesModal({
  title,
  hint,
  places,
  canManage,
  feeding,
  onClose,
}: {
  title: string;
  hint?: string;
  places: Facility[];
  canManage: boolean;
  feeding?: Feeding;
  onClose: () => void;
}) {
  /** The site whose removal is waiting to be confirmed. */
  const [removing, setRemoving] = useState('');
  const [chosen, setChosen] = useState('');
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const change = canManage ? feeding : undefined;
  const picked = change?.existing.find((e) => e.site.id === chosen);

  const move = async (siteId: string, branchId: string) => {
    setBusy(true);
    setFailure('');
    try {
      await api.patch<Facility>(`/facilities/${siteId}`, { branch_id: branchId });
      setRemoving('');
      setChosen('');
      change?.onChanged();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal label={title} onClose={onClose} error={failure} size="md">
      <ModalBody title={title}>
        {hint ? <p className="mb-3 text-sm text-muted">{hint}</p> : null}

        {places.length === 0 ? (
          <p className="text-sm text-muted">No collection site feeds this station yet.</p>
        ) : (
          <ul aria-label={title} className="flex flex-col gap-1.5">
            {places.map((f) => (
              <li key={f.id} className="rounded-field border border-line px-3 py-2">
                <div className="flex items-center gap-3">
                  <FacilityBadge type={f.type} size="sm" />
                  <div className="min-w-0 flex-1">
                    <Link
                      href={`/sites/view?id=${f.id}`}
                      className="block truncate text-[15px] font-semibold text-ink hover:underline"
                    >
                      {f.name}
                    </Link>
                    <p className="text-xs text-muted">
                      {labelFor(FACILITY_TYPES, f.type)} ·{' '}
                      <span className="font-mono">{f.code}</span>
                    </p>
                  </div>
                  {f.status !== 'active' ? <Tag kind="warn">{f.status}</Tag> : null}
                  {canManage ? (
                    <Link
                      href={`/sites/edit?id=${f.id}`}
                      className="text-sm font-semibold text-brand-dark underline"
                    >
                      Edit<span className="sr-only"> {f.name}</span>
                    </Link>
                  ) : null}
                  {change && removing !== f.id ? (
                    <Button variant="ghost" size="sm" onPress={() => setRemoving(f.id)}>
                      Remove<span className="sr-only"> {f.name}</span>
                    </Button>
                  ) : null}
                </div>
                {change && removing === f.id ? (
                  <div className="mt-2 flex flex-wrap items-center gap-2 border-t border-line/60 pt-2">
                    <p className="flex-1 text-sm text-ink" role="status">
                      Remove from this station? The site and its records are kept.
                    </p>
                    <Button
                      variant="danger"
                      size="sm"
                      busy={busy}
                      onPress={() => void move(f.id, NO_BRANCH)}
                    >
                      Yes, remove
                    </Button>
                    <Button variant="ghost" size="sm" onPress={() => setRemoving('')}>
                      Keep
                    </Button>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        )}

        {change ? (
          <div className="mt-4 flex flex-col gap-2 border-t border-line/60 pt-3">
            <h3 className="text-sm font-bold text-ink">Add a site to this station</h3>
            {change.existing.length > 0 ? (
              <>
                <div className="flex flex-wrap items-center gap-2">
                  <Select
                    aria-label="Existing site"
                    className="min-w-48 flex-1 rounded-field border border-line bg-white px-3 py-2 text-sm text-ink"
                    placeholder="Choose an existing site"
                    value={chosen}
                    onChange={setChosen}
                    options={change.existing.map(({ site, from }) => ({
                      value: site.id,
                      label: from ? `${site.name} (now at ${from})` : site.name,
                    }))}
                  />
                  <Button
                    size="sm"
                    disabled={!picked}
                    busy={busy}
                    onPress={() => void move(chosen, change.branchId)}
                  >
                    Add to station
                  </Button>
                </div>
                {picked?.from ? (
                  <p className="text-sm text-warn" role="status">
                    {picked.site.name} will stop feeding {picked.from}.
                  </p>
                ) : null}
              </>
            ) : (
              <p className="text-sm text-muted">There is no other existing site to choose.</p>
            )}
            {change.onAdd ? (
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm text-muted">Not in the list?</span>
                <Button variant="secondary" size="sm" onPress={change.onAdd}>
                  Add new site
                </Button>
              </div>
            ) : null}
          </div>
        ) : null}

        <div className="mt-4">
          <Button variant="ghost" onPress={onClose}>
            Close
          </Button>
        </div>
      </ModalBody>
    </Modal>
  );
}
