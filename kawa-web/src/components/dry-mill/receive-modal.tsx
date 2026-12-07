'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { grams } from '@/lib/dry-mill';
import type { DryMillDocument, DryMillIncoming } from '@/lib/models';
import { formLabel, kilos } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';

const INPUT = 'w-full rounded-field border border-line bg-white px-3 py-2 text-sm';

/** Weighs in a transfer, line by line. The weights start empty so that each is really weighed. */
export function ReceiveModal({
  facilityId,
  transfer,
  onClose,
  onSaved,
}: {
  facilityId: string;
  transfer: DryMillIncoming;
  onClose: () => void;
  onSaved: () => void;
}) {
  // One id for this form, so that pressing again never receives twice.
  const [id] = useState(() => crypto.randomUUID());
  const [rows, setRows] = useState(() =>
    transfer.lines.map((l) => ({ kg: '', sacks: String(l.sacks) })),
  );
  const [note, setNote] = useState('');
  const [failure, setFailure] = useState('');
  const [saving, setSaving] = useState(false);
  const set = (i: number, patch: Partial<(typeof rows)[number]>) =>
    setRows((all) => all.map((r, j) => (j === i ? { ...r, ...patch } : r)));

  const save = async () => {
    if (rows.some((r) => grams(r.kg) === null || !/^\d+$/.test(r.sacks))) {
      setFailure('Weigh every line, giving 0 where nothing arrived, and count the sacks.');
      return;
    }
    setFailure('');
    setSaving(true);
    try {
      await api.post<DryMillDocument>('/dry-mill/receipts', {
        id,
        facility_id: facilityId,
        request_id: transfer.request_id,
        ...(note.trim() ? { note: note.trim() } : {}),
        lines: transfer.lines.map((l, i) => ({
          line_no: l.line_no,
          kg: rows[i]!.kg.trim(),
          sacks: Number(rows[i]!.sacks),
        })),
      });
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal label="Receive coffee" onClose={onClose} error={failure}>
      <ModalBody title={`Receive from ${transfer.from_site}`}>
        <div className="flex flex-col gap-4">
          {transfer.lines.map((l, i) => {
            const name = `${l.grade_name ?? 'Not by grade'} ${formLabel(l.coffee_form).toLowerCase()}`;
            return (
              <fieldset key={l.line_no} className="rounded-field border border-line p-3">
                <legend className="px-1 text-sm font-semibold text-ink">
                  {name}: sent {kilos(l.kg)} in {l.sacks} sacks
                </legend>
                <div className="grid gap-3 sm:grid-cols-2">
                  <label className="text-sm text-ink">
                    Kilos weighed
                    <input
                      inputMode="decimal"
                      className={INPUT}
                      value={rows[i]!.kg}
                      onChange={(e) => set(i, { kg: e.target.value })}
                    />
                  </label>
                  <label className="text-sm text-ink">
                    Sacks counted
                    <input
                      inputMode="numeric"
                      className={INPUT}
                      value={rows[i]!.sacks}
                      onChange={(e) => set(i, { sacks: e.target.value })}
                    />
                  </label>
                </div>
              </fieldset>
            );
          })}
          <label className="text-sm text-ink">
            Note (optional)
            <input
              className={INPUT}
              maxLength={300}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </label>
          <p className="text-sm text-muted">A receipt cannot be changed once saved.</p>
          <div className="flex gap-2">
            <Button busy={saving} onPress={() => void save()}>
              Save receipt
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
