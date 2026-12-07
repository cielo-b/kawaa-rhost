'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { plainDate } from '@/lib/datetime';
import { maxLength, required, useForm } from '@/lib/form';
import type { Session } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';

type Values = { name: string; starts_on: string; ends_on: string; notes: string };

const SERVER_FIELDS: Record<string, keyof Values> = {
  name: 'name',
  starts_on: 'starts_on',
  ends_on: 'ends_on',
  notes: 'notes',
};

/**
 * Correcting a season's name, dates or notes.
 *
 * The code and the currency are not here on purpose: both are stamped on
 * everything the season has priced and bought, and the API will not change
 * them. A season named wrongly is a typo; a season recoded is a different
 * season.
 */
export function EditSeason({ season, onSaved }: { season: Session; onSaved: () => void }) {
  const [failure, setFailure] = useState('');
  const [saved, setSaved] = useState(false);

  const form = useForm<Values>({
    initial: {
      name: season.name,
      starts_on: season.starts_on,
      ends_on: season.ends_on,
      notes: season.notes ?? '',
    },
    rules: {
      name: [required('Give the season a name.'), maxLength(200)],
      starts_on: [
        required('When does buying start?'),
        plainDate('Use a real date, like 2026-03-01.'),
      ],
      ends_on: [
        required('When is it expected to end?'),
        plainDate('Use a real date, like 2026-07-31.'),
      ],
      notes: [maxLength(2000)],
    },
    onSubmit: async (v) => {
      setFailure('');
      setSaved(false);
      if (v.ends_on < v.starts_on) {
        return {
          kind: 'invalid',
          message: 'The season cannot end before it starts.',
          field: 'ends_on' as const,
        };
      }
      try {
        await api.patch<Session>(`/sessions/${season.id}`, {
          name: v.name.trim(),
          starts_on: v.starts_on,
          ends_on: v.ends_on,
          notes: v.notes.trim(),
        });
        setSaved(true);
        onSaved();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: SERVER_FIELDS[fe.field] ?? ('name' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card heading="Season details">
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField field={form.field('name')} label="Name" />
          <TextField
            field={form.field('starts_on')}
            label="Starts on"
            type="date"
            max={form.values.ends_on || undefined}
          />
          <TextField
            field={form.field('ends_on')}
            label="Expected to end on"
            type="date"
            min={form.values.starts_on || undefined}
          />
          <TextField field={form.field('notes')} label="Notes" />
        </div>
        <p className="text-sm text-muted">
          The code ({season.code}) and the currency ({season.currency}) cannot be changed: they are
          recorded on every price and delivery in this season.
        </p>
        <div className="flex items-center gap-3">
          <Button type="submit" variant="secondary" size="sm" busy={form.submitting}>
            Save changes
          </Button>
          {saved ? <span className="text-sm font-semibold text-ok">Saved.</span> : null}
        </div>
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
      </form>
    </Card>
  );
}
