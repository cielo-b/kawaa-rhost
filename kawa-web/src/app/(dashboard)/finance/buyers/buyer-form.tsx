'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import type { BuyerSummary, SavedBuyer } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

/**
 * Adding a buyer with no sale to them yet, or changing one on the list. A buyer coffee was sold to
 * keeps the name it was sold under, since their account is worked out from it, so only their contact
 * can change. Render it inside a `Modal`.
 */
export function BuyerForm({
  buyer,
  onClose,
  onSaved,
}: {
  /** The buyer to change; left out to add one. */
  buyer?: BuyerSummary;
  onClose: () => void;
  onSaved: (message: string) => void;
}) {
  const [failure, setFailure] = useState('');
  const nameLocked = buyer !== undefined && buyer.sales > 0;
  const form = useForm({
    initial: { name: buyer?.buyer ?? '', contact: buyer?.contact ?? '' },
    rules: { name: [required("Type the buyer's name.")] },
    onSubmit: async (v) => {
      setFailure('');
      try {
        if (buyer?.id) {
          await api.patch<SavedBuyer>(`/buyers/${buyer.id}`, {
            ...(nameLocked ? {} : { name: v.name.trim() }),
            contact: v.contact.trim(),
          });
          onSaved(`${v.name.trim()} saved.`);
        } else {
          const saved = await api.post<SavedBuyer>('/buyers', {
            name: v.name.trim(),
            ...(v.contact.trim() ? { contact: v.contact.trim() } : {}),
          });
          onSaved(`${saved.name} is on the list. They are offered when you sell.`);
        }
        return;
      } catch (e) {
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card heading={buyer ? 'Change a buyer' : 'Add a buyer'}>
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <p className="text-sm text-muted">
          {buyer
            ? nameLocked
              ? 'Coffee has been sold to this buyer, so their name stays as it is. You can change how to reach them.'
              : 'No coffee has been sold to this buyer yet, so the name can still change.'
            : 'For a buyer you expect to sell to. They are offered when coffee is sold, before there is any sale to them.'}
        </p>
        <div className="grid gap-4">
          {nameLocked ? (
            <p className="text-sm text-ink">
              <span className="font-semibold">Name: </span>
              {buyer?.buyer}
            </p>
          ) : (
            <TextField
              field={form.field('name')}
              label="Name"
              placeholder="Buyer or exporter name"
            />
          )}
          <TextField
            field={form.field('contact')}
            label="Phone or email"
            hint="How to reach them. Shown when selling."
          />
        </div>
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            {buyer ? 'Save' : 'Add buyer'}
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
