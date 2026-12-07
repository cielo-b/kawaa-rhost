'use client';

import { useRef, useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { maxLength, useForm } from '@/lib/form';
import type { Grade } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { KG_INPUT } from '@/lib/stock';

const FIELD = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

/** The categories dried coffee is split into: the active grades of dry parchment, as configured. */
export const driedCategories = (grades: Grade[]): Grade[] =>
  grades.filter((g) => g.coffee_form === 'dry_parchment' && g.status === 'active');

/**
 * Weighing dried coffee into its categories. The cherry is pulped and dried on beds, which
 * is not recorded; before the coffee goes into the stock it is weighed and split into the
 * categories the cooperative configured (A1, A2, A3, ...). One row per category, with the
 * kilos and the sacks; a category with nothing in it is left empty.
 */
export function BagForm({
  facilityId,
  grades,
  onClose,
  onDone,
}: {
  facilityId: string;
  grades: Grade[];
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const categories = driedCategories(grades);
  const [rows, setRows] = useState<Record<string, { kg: string; sacks: string }>>({});
  const [failure, setFailure] = useState('');
  const requestId = useRef<string>(crypto.randomUUID());

  const form = useForm({
    initial: { note: '' },
    rules: { note: [maxLength(300)] },
    onSubmit: async (v) => {
      setFailure('');
      const used = categories.filter(
        (g) => (rows[g.id]?.kg ?? '').trim() !== '' || (rows[g.id]?.sacks ?? '').trim() !== '',
      );
      if (used.length === 0) {
        setFailure('Give the kilos and sacks of at least one category.');
        return;
      }
      const bad = used.find((g) => {
        const r = rows[g.id]!;
        return (
          !KG_INPUT.test(r.kg.trim()) || Number(r.kg) <= 0 || !/^[1-9]\d{0,5}$/.test(r.sacks.trim())
        );
      });
      if (bad) {
        setFailure(`${bad.name}: kilos like 190 or 62.5, and at least one sack.`);
        return;
      }
      try {
        await api.post('/stock/bagging', {
          id: requestId.current,
          facility_id: facilityId,
          note: v.note.trim(),
          lines: used.map((g) => ({
            grade_id: g.id,
            kg: rows[g.id]!.kg.trim(),
            sacks: Number(rows[g.id]!.sacks),
          })),
        });
        const kg = used.reduce((n, g) => n + Number(rows[g.id]!.kg), 0);
        onDone(
          `Recorded ${kg.toLocaleString('en-US')} kg of dried coffee in ${used.length} categor${used.length === 1 ? 'y' : 'ies'}.`,
        );
      } catch (e) {
        setFailure(errorMessage(e));
      }
    },
  });

  const set = (id: string, patch: Partial<{ kg: string; sacks: string }>) =>
    setRows((r) => ({ ...r, [id]: { ...(r[id] ?? { kg: '', sacks: '' }), ...patch } }));
  const totalKg = categories.reduce((n, g) => n + (Number(rows[g.id]?.kg) || 0), 0);

  return (
    <Card heading="Weigh dried coffee into categories">
      <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-4" noValidate>
        <p className="text-sm text-muted">
          Before the dried coffee goes into the stock, weigh it and split it into its categories.
          Give the kilos and the sacks of each; leave a category empty when there is none.
        </p>
        {categories.length === 0 ? (
          <Banner kind="warn">
            No dried-coffee categories are set up yet. Add grades of dry parchment (A1, A2, A3 …)
            under Grades first.
          </Banner>
        ) : (
          <fieldset className="flex flex-col gap-3 border-0 p-0">
            <legend className="sr-only">Dried coffee by category</legend>
            {categories.map((g) => (
              <div key={g.id} className="grid grid-cols-[1fr_1fr_1fr] items-end gap-3">
                <p className="pb-2 text-base font-bold text-ink">{g.name}</p>
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Kilos
                  <input
                    value={rows[g.id]?.kg ?? ''}
                    inputMode="decimal"
                    className={FIELD}
                    aria-label={`Kilos of ${g.name}`}
                    placeholder="190"
                    onChange={(e) => set(g.id, { kg: e.target.value })}
                  />
                </label>
                <label className="flex flex-col gap-1 text-xs font-semibold text-muted">
                  Sacks
                  <input
                    value={rows[g.id]?.sacks ?? ''}
                    inputMode="numeric"
                    className={FIELD}
                    aria-label={`Sacks of ${g.name}`}
                    placeholder="3"
                    onChange={(e) => set(g.id, { sacks: e.target.value })}
                  />
                </label>
              </div>
            ))}
            <p className="text-sm font-semibold text-ink">
              Total: {totalKg.toLocaleString('en-US', { maximumFractionDigits: 3 })} kg
            </p>
          </fieldset>
        )}
        <TextField field={form.field('note')} label="Note (optional)" />
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting} disabled={categories.length === 0}>
            Record
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
