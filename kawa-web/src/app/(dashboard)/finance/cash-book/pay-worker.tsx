'use client';

import { useState } from 'react';

import { PayMany } from '../../labour/pay-many';

import { Banner, Loading } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import type { Facility, LabourOwed } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

const SELECT_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink';

/**
 * Paying daily workers from the cash book: pick the station and tick who to pay. Each is the same
 * payment as on the Daily workers page, so the books and the worker's record agree.
 *
 * Render it inside a `Modal`.
 */
export function PayWorker({
  onDone,
  onClose,
}: {
  onDone: (message: string) => void;
  onClose: () => void;
}) {
  const user = useSession();
  const [stationId, setStationId] = useState('');

  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const stations = facilities.value.filter(
    (f) => f.type === 'washing_station' && user.can('labour.pay', f.id),
  );
  const station = stations.find((s) => s.id === stationId) ?? stations[0] ?? null;

  const owed = useResource<LabourOwed[] | null>(
    () =>
      station
        ? api.items<LabourOwed>('/labour/owed', { facility_id: station.id })
        : Promise.resolve(null),
    null,
    [station?.id],
  );
  const workers = owed.value ?? [];

  return (
    <section className="flex flex-col gap-4 p-5">
      <h2 className="text-base font-bold text-ink">Pay daily workers</h2>
      {facilities.error ? <Banner kind="danger">{errorMessage(facilities.error)}</Banner> : null}
      {owed.error ? <Banner kind="danger">{errorMessage(owed.error)}</Banner> : null}

      {facilities.isLoading ? (
        <Loading />
      ) : !station ? (
        <Banner kind="warn">You are not able to pay workers at any station.</Banner>
      ) : (
        <>
          {stations.length > 1 ? (
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              Station
              <Select
                value={station.id}
                className={SELECT_CLASS}
                onChange={setStationId}
                options={stations.map((s) => ({ value: s.id, label: s.name }))}
              />
            </label>
          ) : null}

          {owed.isLoading ? (
            <Loading label="Loading who is owed…" />
          ) : workers.length === 0 ? (
            <Banner kind="info">Nobody at {station.name} is owed anything.</Banner>
          ) : (
            <PayMany key={station.id} workers={workers} onClose={onClose} onDone={onDone} />
          )}
        </>
      )}
    </section>
  );
}
