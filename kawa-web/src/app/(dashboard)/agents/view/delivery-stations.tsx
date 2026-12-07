'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { SitePicker } from '@/components/ui/site-picker';
import { api } from '@/lib/api';
import type { Agent, Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

/**
 * The washing stations an agent may send coffee to. With none chosen they may send to any; the API
 * and the phone app hold them to the ones chosen.
 */
export function DeliveryStations({
  agent,
  facilities,
  canEdit,
  onSaved,
}: {
  agent: Agent;
  facilities: Facility[];
  canEdit: boolean;
  onSaved: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const [chosen, setChosen] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState('');

  const current = agent.delivery_stations.map((s) => s.facility_id);
  // A station chosen earlier and since closed is still listed, so it can be unticked.
  const offered = facilities.filter(
    (f) => (f.type === 'washing_station' && f.status === 'active') || current.includes(f.id),
  );

  const open = () => {
    setChosen(current);
    setFailure('');
    setEditing(true);
  };

  const save = async () => {
    setSaving(true);
    setFailure('');
    try {
      await api.put<Agent>(`/agents/${agent.id}/delivery-stations`, { facility_ids: chosen });
      setEditing(false);
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card heading="Delivery stations">
      <div className="flex flex-col gap-3">
        {agent.delivery_stations.length === 0 ? (
          <p className="text-sm text-muted">
            None chosen, so they may send coffee to any washing station.
          </p>
        ) : (
          <ul className="flex flex-col gap-1.5 text-sm">
            {agent.delivery_stations.map((s) => (
              <li key={s.facility_id} className="font-semibold text-ink">
                {s.facility_name}
              </li>
            ))}
          </ul>
        )}
        {canEdit ? (
          <div>
            <Button variant="secondary" size="sm" onPress={open}>
              Choose stations
            </Button>
          </div>
        ) : null}
      </div>

      {editing ? (
        <Modal
          label="Choose delivery stations"
          size="md"
          error={failure}
          onClose={() => setEditing(false)}
        >
          <ModalBody title={`Where ${agent.full_name} delivers cherry`}>
            <div className="flex flex-col gap-4">
              <SitePicker
                sites={offered}
                selected={chosen}
                onChange={setChosen}
                label="Washing stations"
                hint="They may send coffee to the stations ticked here only. Tick none to allow any station."
              />
              <div className="flex gap-2">
                <Button busy={saving} onPress={() => void save()}>
                  Save
                </Button>
                <Button variant="ghost" onPress={() => setEditing(false)}>
                  Cancel
                </Button>
              </div>
            </div>
          </ModalBody>
        </Modal>
      ) : null}
    </Card>
  );
}
