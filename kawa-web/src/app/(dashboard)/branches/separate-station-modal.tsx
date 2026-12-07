'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import type { Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { NO_BRANCH } from '@/lib/site-form';

/** Takes a washing station out of a record it shares with others, after saying what changes. */
export function SeparateStationModal({
  station,
  others,
  onClose,
  onSaved,
}: {
  station: Facility;
  /** The stations it shares with now. */
  others: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const title = `Separate ${station.name}`;

  const separate = async () => {
    setBusy(true);
    setFailure('');
    try {
      await api.patch<Facility>(`/facilities/${station.id}`, { branch_id: NO_BRANCH });
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
      setBusy(false);
    }
  };

  return (
    <Modal label={title} onClose={onClose} error={failure} size="md">
      <ModalBody title={title}>
        <ul className="mb-4 list-disc pl-5 text-sm text-ink">
          <li>
            {station.name} stops sharing with {others}.
          </li>
          <li>
            The collection sites stay with {others}. Move any that feed {station.name} with each
            site&apos;s Edit.
          </li>
          <li>The staff of one will no longer see the sites of the other.</li>
        </ul>
        <div className="flex gap-2">
          <Button onPress={() => void separate()} busy={busy}>
            Separate
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </ModalBody>
    </Modal>
  );
}
