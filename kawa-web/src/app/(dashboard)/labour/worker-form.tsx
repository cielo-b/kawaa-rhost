'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, pattern, required, useForm } from '@/lib/form';
import type { LabourWorker } from '@/lib/models';
import { AMOUNT_PATTERN } from '@/lib/money';
import { errorMessage } from '@/lib/problem';

/**
 * Adding a daily worker, or editing one. Each person has their own daily rate.
 * Changing the rate of someone already on the register is the manager's
 * (`labour.rate.set`), so without it the field is left out and the rest still
 * saves; a new worker always needs one.
 */
export function WorkerForm({
  facilityId,
  worker,
  canSetRate,
  onClose,
  onSaved,
}: {
  facilityId: string;
  /** Set to edit this worker; left out to add one. */
  worker?: LabourWorker;
  canSetRate: boolean;
  onClose: () => void;
  onSaved: (message: string) => void;
}) {
  const [failure, setFailure] = useState('');
  const showRate = !worker || canSetRate;

  const form = useForm({
    initial: {
      full_name: worker?.full_name ?? '',
      phone: worker?.phone ?? '',
      task: worker?.task ?? '',
      daily_rate: worker ? String(Number(worker.daily_rate)) : '',
    },
    rules: {
      full_name: [required('Give their name.'), maxLength(120)],
      phone: [maxLength(30)],
      task: [maxLength(60)],
      daily_rate: showRate
        ? [required('What does a full day pay?'), pattern(AMOUNT_PATTERN, 'An amount like 1500.')]
        : [],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        if (worker) {
          await api.patch(`/labour/workers/${worker.id}`, {
            full_name: v.full_name.trim(),
            phone: v.phone.trim(),
            task: v.task.trim(),
            ...(showRate ? { daily_rate: v.daily_rate.trim() } : {}),
          });
          onSaved(`${v.full_name.trim()} updated.`);
        } else {
          await api.post('/labour/workers', {
            facility_id: facilityId,
            full_name: v.full_name.trim(),
            phone: v.phone.trim(),
            task: v.task.trim(),
            daily_rate: v.daily_rate.trim(),
          });
          onSaved(`${v.full_name.trim()} added.`);
        }
      } catch (e) {
        setFailure(errorMessage(e));
      }
    },
  });

  return (
    <Card heading={worker ? `Edit ${worker.full_name}` : 'Add a daily worker'}>
      <form onSubmit={form.submit} className="flex max-w-xl flex-col gap-4" noValidate>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField field={form.field('full_name')} label="Name" autoComplete="name" />
          <TextField field={form.field('phone')} label="Phone" type="tel" autoComplete="tel" />
          <TextField
            field={form.field('task')}
            label="Usual task"
            hint="Sorting, offloading, drying beds…"
          />
          {showRate ? (
            <TextField
              field={form.field('daily_rate')}
              label="Daily rate"
              inputMode="decimal"
              hint="What this person earns for a full day. A half day pays half."
            />
          ) : null}
        </div>
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            {worker ? 'Save' : 'Add worker'}
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
