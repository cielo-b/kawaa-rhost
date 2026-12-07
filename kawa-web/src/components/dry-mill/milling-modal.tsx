'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { grams, outturn, weighedLines, type Weighed } from '@/lib/dry-mill';
import type { DryMillDocument, DryMillLine, DryMillScreen } from '@/lib/models';
import { kilos } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

import { WeighList } from './weigh-list';

const INPUT = 'w-full rounded-field border border-line bg-white px-3 py-2 text-sm';
/** Parchment that was not weighed by category has no grade id to know it by. */
const NO_GRADE = 'none';

/** Parchment put through the mill by category, and the green coffee weighed out on each screen. */
export function MillingModal({
  facilityId,
  parchment,
  onClose,
  onSaved,
}: {
  facilityId: string;
  parchment: DryMillLine[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [id] = useState(() => crypto.randomUUID());
  const [used, setUsed] = useState<Weighed>({});
  const [weighed, setWeighed] = useState<Weighed>({});
  const [note, setNote] = useState('');
  const [failure, setFailure] = useState('');
  const [saving, setSaving] = useState(false);
  const screens = useResource<DryMillScreen[]>(
    () => api.items<DryMillScreen>('/dry-mill/screens'),
    [],
    [],
  );
  const green = screens.value.filter((s) => s.status === 'active');
  const into = weighedLines(
    parchment.map((p) => p.grade_id ?? NO_GRADE),
    used,
  );
  const out = weighedLines(
    green.map((s) => s.id),
    weighed,
  );

  const save = async () => {
    const over = into.lines.find((l) => {
      const held = parchment.find((p) => (p.grade_id ?? NO_GRADE) === l.key);
      return held && (grams(l.kg) ?? 0) > Math.round(Number(held.kg) * 1000);
    });
    const problem = into.problem
      ? `Parchment milled: ${into.problem}`
      : over
        ? 'More parchment is entered than is held.'
        : out.problem
          ? `Screens: ${out.problem}`
          : out.totalKg > into.totalKg
            ? 'The green coffee cannot weigh more than the parchment it came from.'
            : '';
    setFailure(problem);
    if (problem) return;
    setSaving(true);
    try {
      await api.post<DryMillDocument>('/dry-mill/millings', {
        id,
        facility_id: facilityId,
        ...(note.trim() ? { note: note.trim() } : {}),
        parchment: into.lines.map((l) => ({
          grade_id: l.key === NO_GRADE ? null : l.key,
          kg: l.kg,
          sacks: l.sacks,
        })),
        green: out.lines.map((l) => ({ grade_id: l.key, kg: l.kg, sacks: l.sacks })),
      });
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal label="Weigh into screens" onClose={onClose} error={failure}>
      <ModalBody title="Weigh into screens">
        <div className="flex flex-col gap-5">
          <WeighList
            title="Parchment milled, by category"
            items={parchment.map((p) => ({
              key: p.grade_id ?? NO_GRADE,
              name: p.grade_name ?? 'Not by category',
              hint: `${kilos(p.kg)} held in ${p.sacks} sacks`,
            }))}
            value={used}
            onChange={setUsed}
          />
          {!screens.isLoading && green.length === 0 ? (
            <p className="rounded-field bg-warn-soft px-4 py-3 text-sm text-warn">
              No screen is registered. Register the screens on the dry mill page first.
            </p>
          ) : (
            <WeighList
              title="Green coffee weighed, by screen"
              items={green.map((s) => ({ key: s.id, name: s.name }))}
              value={weighed}
              onChange={setWeighed}
            />
          )}
          <p className="text-sm font-semibold text-ink" role="status">
            {kilos(String(into.totalKg))} in · {kilos(String(out.totalKg))} green out
            {outturn(into.totalKg, out.totalKg)
              ? ` · out-turn ${outturn(into.totalKg, out.totalKg)}`
              : ''}
          </p>
          <label className="text-sm text-ink">
            Note (optional)
            <input
              className={INPUT}
              maxLength={300}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </label>
          <p className="text-sm text-muted">This cannot be changed once saved.</p>
          <div className="flex gap-2">
            <Button busy={saving} onPress={() => void save()}>
              Save the weighing
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}
