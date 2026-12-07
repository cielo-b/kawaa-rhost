'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, minLength, pattern, required, useForm } from '@/lib/form';
import type { StockTolerance } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { KG_INPUT, kgText } from '@/lib/stock';

export default function StockLimitPage() {
  return (
    <Guard orgWide permissions={['stock.tolerance.manage']}>
      <StockLimit />
    </Guard>
  );
}

/** Waits for the saved limit, because the form takes its values once. */
function StockLimit() {
  const [saved, setSaved] = useState(false);
  const limit = useResource<StockTolerance | null>(
    () => api.get<StockTolerance>('/stock/tolerance'),
    null,
    [],
  );

  return (
    <>
      <PageHeader
        title="Stock limit"
        subtitle="How far a count may differ from what the books say before somebody else must approve it."
      >
        <LinkButton href="/limits" variant="secondary">
          ← All limits
        </LinkButton>
      </PageHeader>
      {limit.error ? (
        <Banner kind="danger">{errorMessage(limit.error)}</Banner>
      ) : !limit.value ? (
        <Loading label="Loading the stock limit…" />
      ) : (
        <div className="flex max-w-2xl flex-col gap-5">
          {saved ? <Banner kind="ok">Saved. It applies to counts made from now on.</Banner> : null}
          <LimitForm
            key={JSON.stringify(limit.value)}
            current={limit.value}
            onChange={() => setSaved(false)}
            onSaved={() => {
              setSaved(true);
              limit.reload();
            }}
          />
        </div>
      )}
    </>
  );
}

type Values = { free_kg: string; reason: string };

function LimitForm({
  current,
  onChange,
  onSaved,
}: {
  current: StockTolerance;
  onChange: () => void;
  onSaved: () => void;
}) {
  const [failure, setFailure] = useState('');
  const form = useForm<Values>({
    initial: { free_kg: String(Number(current.free_kg)), reason: '' },
    rules: {
      free_kg: [
        required('Enter an amount in kg, or 0.'),
        pattern(KG_INPUT, 'A weight in kg, like 5 or 2.5.'),
      ],
      reason: [required('Say why the limit is changing.'), minLength(3), maxLength(300)],
    },
    onSubmit: async (v) => {
      setFailure('');
      onChange();
      try {
        await api.put<StockTolerance>('/stock/tolerance', {
          free_kg: v.free_kg.trim(),
          reason: v.reason.trim(),
        });
        onSaved();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: fe.field as keyof Values,
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  const typed = Number(form.values.free_kg);
  const ok = KG_INPUT.test(form.values.free_kg.trim());

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
      <Card heading="Difference accepted without approval">
        <p className="mb-4 text-sm text-muted">
          When the storekeeper counts, each line is compared with the books. A difference of up to
          this many kilos, either way, is accepted and put into the books at once. A larger one
          waits until somebody other than the person who counted approves it. Set 0 to have every
          difference approved. Now it is <strong>{kgText(current.free_kg)}</strong>.
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            field={form.field('free_kg')}
            label="Allowed difference (kg)"
            placeholder="5"
            inputMode="decimal"
          />
          <TextField field={form.field('reason')} label="Why is it changing?" />
        </div>
        {ok ? (
          <p className="mt-4 text-sm text-ink" role="status">
            {typed === 0
              ? 'Every difference, even the smallest, will wait for approval.'
              : `A count 2 kg off is ${typed >= 2 ? 'accepted at once' : 'sent for approval'}, and one ${typed + 1} kg off waits for approval.`}
          </p>
        ) : null}
      </Card>
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      <div>
        <Button type="submit" busy={form.submitting}>
          Save the limit
        </Button>
      </div>
    </form>
  );
}
