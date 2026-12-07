'use client';

import { useState } from 'react';

import { RegulatorAccessPicker, grantsOf, type AccessChoice } from '@/components/regulator-access';
import { SetPricesOption } from '@/components/set-prices-option';
import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import type { Organization, RegulatorGrant } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

/** Changes which cooperatives a regulator may see, and what of each. */
export function AccessModal({
  regulator,
  onClose,
}: {
  regulator: Organization;
  onClose: () => void;
}) {
  const [choice, setChoice] = useState<AccessChoice | null>(null);
  const [failure, setFailure] = useState('');
  const [saving, setSaving] = useState(false);
  const { isPlatformAdmin } = useSession();
  /** Null until the switch is touched, so saving leaves it as it is. */
  const [setsPrices, setSetsPrices] = useState<boolean | null>(null);

  const cooperatives = useResource(
    async () =>
      (await api.items<Organization>('/organizations')).filter((o) => o.type === 'cooperative'),
    [] as Organization[],
    [],
  );
  const current = useResource(
    () =>
      api.get<{ items: RegulatorGrant[]; can_set_prices: boolean }>(
        `/organizations/${regulator.id}/regulator-access`,
      ),
    { items: [], can_set_prices: false },
    [regulator.id],
  );

  // What is saved until the user changes something; derived, not copied into state.
  const saved: AccessChoice = Object.fromEntries(
    current.value.items.map((g) => [g.cooperative_id, g.scopes]),
  );
  const shown = choice ?? saved;

  const save = async () => {
    setFailure('');
    setSaving(true);
    try {
      await api.put(`/organizations/${regulator.id}/regulator-access`, {
        items: grantsOf(shown),
        ...(setsPrices === null ? {} : { can_set_prices: setsPrices }),
      });
      onClose();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal label={`What ${regulator.name} may see`} onClose={onClose} error={failure}>
      <ModalBody title={`What ${regulator.name} may see`}>
        <RegulatorAccessPicker
          cooperatives={cooperatives.value}
          loading={cooperatives.isLoading || current.isLoading}
          value={shown}
          onChange={setChoice}
        />
        {isPlatformAdmin && !current.isLoading ? (
          <div className="mt-4">
            <SetPricesOption
              checked={setsPrices ?? current.value.can_set_prices}
              onChange={setSetsPrices}
            />
          </div>
        ) : null}
        <div className="mt-4 flex gap-2">
          <Button
            busy={saving}
            disabled={current.isLoading || !!current.error}
            onPress={() => void save()}
          >
            Save
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </ModalBody>
    </Modal>
  );
}
