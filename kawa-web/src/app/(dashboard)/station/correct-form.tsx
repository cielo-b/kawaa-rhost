'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { minLength, pattern, required, useForm } from '@/lib/form';
import type { Dispatch, Grade } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { formatKg } from '@/lib/station';

const WEIGHT = /^\d{1,7}(\.\d{1,3})?$/;

/**
 * Putting right a weighing the receptionist got wrong. The grades are typed
 * again, their sum is the new total, and a reason is required: what the
 * weighing said before is kept by the API with who changed it.
 */
export function CorrectWeightForm({
  load,
  grades,
  onClose,
  onSaved,
}: {
  load: Dispatch;
  grades: Grade[];
  onClose: () => void;
  onSaved: (message: string) => void;
}) {
  const [failure, setFailure] = useState('');
  const had = new Map((load.lines ?? []).map((l) => [l.grade_id, l.received_kg]));
  // The grades of this kind of coffee still in use, and any the load already has.
  const options = grades.filter(
    (g) => g.coffee_form === load.coffee_form && (g.status === 'active' || had.has(g.id)),
  );
  const [kg, setKg] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      options.map((g) => [g.id, had.has(g.id) ? String(Number(had.get(g.id))) : '']),
    ),
  );
  const badGrade = options.find((g) => (kg[g.id] ?? '') !== '' && !WEIGHT.test(kg[g.id] ?? ''));
  const total = options.reduce((sum, g) => sum + (Number(kg[g.id]) || 0), 0);

  const form = useForm({
    initial: { sacks: load.received_sacks == null ? '' : String(load.received_sacks), reason: '' },
    rules: {
      sacks: [pattern(/^\d{1,5}$/, 'A whole number of sacks.')],
      reason: [
        required('Say what was wrong, so the record explains itself.'),
        minLength(3, 'A few words, please.'),
      ],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (badGrade || total <= 0) {
        setFailure('Give the weight of at least one grade, in kg, like 62.5.');
        return;
      }
      try {
        await api.post(`/dispatches/${load.id}/receipt-correction`, {
          lines: options
            .filter((g) => Number(kg[g.id]) > 0)
            .map((g) => ({ grade_id: g.id, kg: kg[g.id]!.trim() })),
          ...(v.sacks.trim() ? { received_sacks: Number(v.sacks) } : {}),
          reason: v.reason.trim(),
        });
        onSaved(`Weight of ${load.slip_number} corrected to ${formatKg(total)}.`);
      } catch (e) {
        setFailure(errorMessage(e));
      }
    },
  });

  return (
    <Card heading={`Correct the weight of ${load.slip_number}`}>
      <p className="mb-4 text-sm text-muted">
        Weighed as {formatKg(Number(load.received_kg))}. The difference from what was sent and the
        transporter’s fee are worked out again. The first weighing stays on record.
      </p>
      <form onSubmit={form.submit} className="flex max-w-xl flex-col gap-4" noValidate>
        <fieldset className="grid gap-4 border-0 p-0 sm:grid-cols-2">
          <legend className="mb-2 text-sm font-semibold text-ink">Weight of each grade (kg)</legend>
          {options.map((g) => (
            <label key={g.id} className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              {g.name}
              <input
                inputMode="decimal"
                value={kg[g.id] ?? ''}
                aria-invalid={badGrade?.id === g.id ? true : undefined}
                className="w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink"
                onChange={(e) => setKg({ ...kg, [g.id]: e.target.value })}
              />
            </label>
          ))}
        </fieldset>
        <p className="text-sm font-semibold text-ink">New total: {formatKg(total)}</p>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField field={form.field('sacks')} label="Sacks" inputMode="numeric" />
          <TextField field={form.field('reason')} label="Reason" />
        </div>
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Save correction
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
