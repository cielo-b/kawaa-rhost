'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { maxLength, minLength, pattern, required, useForm } from '@/lib/form';
import type { WeightTolerance } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { allowedGrams, editableKg, KG_PATTERN, kgText, PERCENT_PATTERN } from '@/lib/weight-limit';

export default function WeightLimitPage() {
  return (
    <Guard orgWide permissions={['weight.tolerance.manage']}>
      <WeightLimit />
    </Guard>
  );
}

/** Waits for the saved limit, because the form takes its values once. */
function WeightLimit() {
  const [saved, setSaved] = useState(false);
  const limit = useResource<WeightTolerance | null>(
    () => api.get<WeightTolerance>('/weight-tolerance'),
    null,
    [],
  );

  return (
    <>
      <PageHeader
        title="Weight limit"
        subtitle="How much two weighings of the same coffee may differ before it is flagged for a manager."
      >
        <LinkButton href="/limits" variant="secondary">
          ← All limits
        </LinkButton>
      </PageHeader>
      {limit.error ? (
        <Banner kind="danger">{errorMessage(limit.error)}</Banner>
      ) : !limit.value ? (
        <Loading label="Loading the weight limit…" />
      ) : (
        <div className="flex max-w-2xl flex-col gap-5">
          {saved ? <Banner kind="ok">Saved. It applies to weighings from now on.</Banner> : null}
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

/** Loads of these sizes show what a limit means in kilos. */
const EXAMPLES = [20, 80, 150, 640, 3000];

type Values = { percent: string; min_kg: string; max_kg: string; reason: string };

function LimitForm({
  current,
  onChange,
  onSaved,
}: {
  current: WeightTolerance;
  onChange: () => void;
  onSaved: () => void;
}) {
  const [failure, setFailure] = useState('');
  const form = useForm<Values>({
    initial: {
      percent: String(Number(current.percent)),
      min_kg: editableKg(current.min_kg),
      max_kg: editableKg(current.max_kg),
      reason: '',
    },
    rules: {
      percent: [
        required('Enter a percentage.'),
        pattern(PERCENT_PATTERN, 'From 0 to 50, with at most two decimals.'),
      ],
      min_kg: [pattern(KG_PATTERN, 'A weight in kg, like 0.5, or leave it empty.')],
      max_kg: [pattern(KG_PATTERN, 'A weight in kg, like 10, or leave it empty.')],
      reason: [required('Say why the limit is changing.'), minLength(3), maxLength(500)],
    },
    onSubmit: async (v) => {
      setFailure('');
      onChange();
      if (v.min_kg.trim() && v.max_kg.trim() && Number(v.min_kg) > Number(v.max_kg)) {
        return {
          kind: 'invalid',
          message: 'The maximum must not be less than the minimum.',
          field: 'max_kg' as const,
        };
      }
      try {
        await api.put<WeightTolerance>('/weight-tolerance', {
          percent: v.percent.trim(),
          min_kg: v.min_kg.trim(),
          max_kg: v.max_kg.trim(),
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

  const typed = {
    percent: form.values.percent,
    minKg: form.values.min_kg,
    maxKg: form.values.max_kg,
  };

  return (
    <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
      <Card heading="Allowed difference">
        <p className="mb-4 text-sm text-muted">
          A percentage of the sent weight, kept between a minimum and a maximum in kilos if you set
          them. It counts both ways, less or more, for loads weighed at a washing station and for
          farmers&rsquo; coffee weighed at a site. A change applies to weighings made after it.
        </p>
        <div className="grid gap-4 sm:grid-cols-3">
          <TextField field={form.field('percent')} label="Percentage" placeholder="1" />
          <TextField
            field={form.field('min_kg')}
            label="At least (kg)"
            placeholder="0.5"
            hint="So small loads are not flagged over scale differences."
          />
          <TextField
            field={form.field('max_kg')}
            label="At most (kg)"
            placeholder="10"
            hint="So big loads cannot lose much unnoticed."
          />
        </div>
      </Card>

      <Card heading="What it means">
        <Table caption="Allowed difference for loads of different sizes">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Load sent
              </th>
              <th scope="col" className={TH}>
                Not flagged up to
              </th>
            </tr>
          </thead>
          <tbody>
            {EXAMPLES.map((kg) => {
              const allowed = allowedGrams(typed, kg);
              return (
                <tr key={kg}>
                  <th scope="row" className={`${TD} font-semibold text-ink`}>
                    {kgText(kg * 1000)}
                  </th>
                  <td className={TD}>{allowed === null ? '—' : kgText(allowed)}</td>
                </tr>
              );
            })}
          </tbody>
        </Table>
      </Card>

      <Card heading="Why it is changing">
        <TextField
          field={form.field('reason')}
          label="Reason"
          hint="Kept with your name in the record of changes."
        />
      </Card>

      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      <div>
        <Button type="submit" busy={form.submitting}>
          Save limit
        </Button>
      </div>
    </form>
  );
}
