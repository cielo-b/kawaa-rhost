'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import type { MillingFee, MillingFees } from '@/lib/models';
import { AMOUNT_PATTERN, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

/** What the dry mill charges to screen a client's coffee, set where prices are set. */
export function MillingFeeCard() {
  const { hasDryMill } = useSession();
  return hasDryMill ? <FeeCard /> : null;
}

function FeeCard() {
  const { canOrgWide } = useSession();
  const [setting, setSetting] = useState(false);
  const fees = useResource<MillingFees>(
    () => api.get<MillingFees>('/dry-mill/fee'),
    { current: null, items: [] },
    [],
  );
  const { current, items } = fees.value;

  return (
    <div className="mt-6">
      <Card heading="Dry mill screening fee">
        <p className="mb-3 text-sm text-muted">
          Charged to anyone who brings their coffee to be screened, for each kilo of parchment
          received. A lot keeps the fee in force when it came in.
        </p>
        {fees.isLoading ? (
          <Loading />
        ) : fees.error ? (
          <Banner kind="danger">{errorMessage(fees.error)}</Banner>
        ) : (
          <div className="flex flex-wrap items-center justify-between gap-3">
            {current ? (
              <p>
                <span className="text-2xl font-extrabold text-ink">
                  {formatPrice(current.price_per_kg, current.currency)}
                </span>
                <span className="ml-1 text-sm font-semibold text-muted">
                  {current.currency} / kg
                </span>
                <span className="block text-xs text-muted">
                  From {new Date(current.effective_from).toLocaleDateString()}
                  {items.length > 1 ? ` · ${items.length} fees recorded` : ''}
                </span>
              </p>
            ) : (
              <p className="text-sm text-warn">
                No fee is set, so no client coffee can be received.
              </p>
            )}
            {canOrgWide('pricing.create') ? (
              <Button variant="secondary" onPress={() => setSetting(true)}>
                {current ? 'Change the fee' : 'Set the fee'}
              </Button>
            ) : null}
          </div>
        )}
      </Card>
      {setting ? (
        <SetFee
          onClose={() => setSetting(false)}
          onSaved={() => {
            setSetting(false);
            fees.reload();
          }}
        />
      ) : null}
    </div>
  );
}

function SetFee({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [failure, setFailure] = useState('');
  const form = useForm({
    initial: { price: '', notes: '' },
    rules: {
      price: [
        required('What is the fee per kilo?'),
        pattern(AMOUNT_PATTERN, 'Digits and at most two decimals, like 50 or 50.50.'),
      ],
      notes: [maxLength(500)],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.post<MillingFee>('/dry-mill/fee', {
          price_per_kg: v.price.trim(),
          ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
        });
        onSaved();
      } catch (e) {
        setFailure(errorMessage(e));
      }
    },
  });
  return (
    <Modal label="Set the screening fee" onClose={onClose} error={failure} size="md">
      <ModalBody title="Set the screening fee">
        <form onSubmit={form.submit} noValidate className="flex flex-col gap-4">
          <TextField
            field={form.field('price')}
            label="Fee per kg of parchment received"
            inputMode="decimal"
            placeholder="50"
            hint="It applies from now, to coffee received after this."
          />
          <TextField field={form.field('notes')} label="Note" />
          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Save
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      </ModalBody>
    </Modal>
  );
}
