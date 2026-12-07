'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Empty, Loading, PageHeader } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { toRfc3339 } from '@/lib/datetime';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import {
  COFFEE_FORMS,
  labelFor,
  type CoffeeForm,
  type RegulatorMinimumPrice,
  type RegulatorMinimumPrices,
} from '@/lib/models';
import { AMOUNT_PATTERN, formatPrice } from '@/lib/money';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function MinimumPricesPage() {
  const session = useSession();
  if (!session.isRegulator) {
    return <Banner kind="warn">This page is for regulators.</Banner>;
  }
  return (
    <Guard permissions={['oversight.view']}>
      <MinimumPrices />
    </Guard>
  );
}

/** The regulator's own minimum price per kilo, which its reports are checked against. */
function MinimumPrices() {
  const { can } = useSession();
  const [adding, setAdding] = useState(false);
  const prices = useResource<RegulatorMinimumPrices>(
    () => api.get<RegulatorMinimumPrices>('/oversight/minimum-prices'),
    { allowed: false, items: [] },
    [],
  );
  const { allowed, items } = prices.value;

  return (
    <>
      <PageHeader
        title="Minimum prices"
        subtitle="Your minimum per kilo. You are warned when a cooperative you oversee buys below it; cooperatives are not held to it and do not see it."
      >
        {allowed && can('oversight.minimum_price.manage') ? (
          <Button onPress={() => setAdding(true)}>Set a minimum price</Button>
        ) : null}
      </PageHeader>

      {prices.isLoading ? (
        <Loading />
      ) : prices.error ? (
        <Banner kind="danger">{errorMessage(prices.error)}</Banner>
      ) : (
        <div className="flex flex-col gap-4">
          {!allowed ? (
            <Banner kind="warn">
              Your organization is not allowed to set prices. The platform administrator can switch
              this on.
              {items.length > 0 ? ' Until then, nothing is checked against those below.' : ''}
            </Banner>
          ) : null}
          {items.length === 0 ? (
            <Empty title="No minimum price set" />
          ) : (
            <Table caption="Minimum prices, newest first">
              <thead>
                <tr>
                  {['Coffee', 'Minimum per kg', 'In force from', 'Note'].map((h) => (
                    <th key={h} scope="col" className={TH}>
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {items.map((p) => (
                  <tr key={p.id}>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {labelFor(COFFEE_FORMS, p.coffee_form)}
                    </th>
                    <td className={TD}>
                      {formatPrice(p.price_per_kg, p.currency)} {p.currency}
                    </td>
                    <td className={TD}>{new Date(p.effective_from).toLocaleString()}</td>
                    <td className={TD}>{p.notes ?? '—'}</td>
                  </tr>
                ))}
              </tbody>
            </Table>
          )}
        </div>
      )}

      {adding ? (
        <SetMinimum
          onClose={() => setAdding(false)}
          onSaved={() => {
            setAdding(false);
            prices.reload();
          }}
        />
      ) : null}
    </>
  );
}

const INITIAL = {
  coffee_form: 'cherry' as CoffeeForm,
  price_per_kg: '',
  effective_from: '',
  notes: '',
};

type Values = typeof INITIAL;

function SetMinimum({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [failure, setFailure] = useState('');
  const form = useForm<Values>({
    initial: INITIAL,
    rules: {
      coffee_form: [required()],
      price_per_kg: [
        required('What is the minimum price?'),
        pattern(AMOUNT_PATTERN, 'Digits and at most two decimals, like 600 or 600.50.'),
      ],
      notes: [maxLength(500)],
    },
    onSubmit: async (v) => {
      setFailure('');
      let from: string | undefined;
      if (v.effective_from.trim() !== '') {
        const rfc = toRfc3339(v.effective_from);
        if (rfc === null) {
          return {
            kind: 'invalid',
            message: 'That is not a date and time.',
            field: 'effective_from' as const,
          };
        }
        from = rfc;
      }
      try {
        await api.post<RegulatorMinimumPrice>('/oversight/minimum-prices', {
          coffee_form: v.coffee_form,
          price_per_kg: v.price_per_kg.trim(),
          ...(from ? { effective_from: from } : {}),
          ...(v.notes.trim() ? { notes: v.notes.trim() } : {}),
        });
        onSaved();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          setFailure(e.fields.map((f) => `${f.field}: ${f.message}`).join('\n'));
          return;
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Modal label="Set a minimum price" onClose={onClose} error={failure} size="md">
      <ModalBody title="Set a minimum price">
        <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
          <SelectField field={form.field('coffee_form')} label="Coffee" options={COFFEE_FORMS} />
          <TextField
            field={form.field('price_per_kg')}
            label="Minimum price per kg"
            inputMode="decimal"
            placeholder="600"
          />
          <TextField
            field={form.field('effective_from')}
            label="In force from"
            type="datetime-local"
            hint="Leave empty for now. A past date also checks what was bought since then."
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
