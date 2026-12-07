'use client';

import { useState } from 'react';

import { CancelModal } from '@/components/cancel-modal';
import { Button } from '@/components/ui/button';
import { Empty, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { documentResult } from '@/lib/dry-mill';
import type { DryMillDocument } from '@/lib/models';
import { kilos } from '@/lib/oversight';

const SHOW = [
  { value: '', label: 'Everything' },
  { value: 'receipt', label: 'Received' },
  { value: 'milling', label: 'Milled' },
];

/** The latest receipts and millings, newest first. */
export function History({
  documents,
  mayCorrect,
  onChanged,
}: {
  documents: DryMillDocument[];
  mayCorrect: boolean;
  onChanged: () => void;
}) {
  const [kind, setKind] = useState('');
  const [wrong, setWrong] = useState<DryMillDocument | null>(null);
  const shown = documents.filter((d) => !kind || d.kind === kind);
  return (
    <div className="flex flex-col gap-3">
      <fieldset className="flex flex-wrap gap-2">
        <legend className="sr-only">Records to show</legend>
        {SHOW.map((s) => (
          <label
            key={s.label}
            className={`cursor-pointer rounded-full border px-4 py-1.5 text-sm font-semibold has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 ${
              kind === s.value
                ? 'border-transparent bg-brand text-white'
                : 'border-line bg-white text-ink hover:bg-brand-soft'
            }`}
          >
            <input
              type="radio"
              name="record-kind"
              className="sr-only"
              checked={kind === s.value}
              onChange={() => setKind(s.value)}
            />
            {s.label}
          </label>
        ))}
      </fieldset>
      {shown.length === 0 ? (
        <Empty title="Nothing recorded yet" />
      ) : (
        <Table caption="Latest receipts and millings">
          <thead>
            <tr>
              {['When', 'What', 'Lines', 'In', 'Out', 'Result'].map((h) => (
                <th key={h} scope="col" className={TH}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {shown.map((d) => {
              const result = documentResult(d);
              return (
                <tr key={d.id}>
                  <th scope="row" className={`${TD} font-normal`}>
                    <span className="block font-medium text-ink">
                      {new Date(d.recorded_at).toLocaleString()}
                    </span>
                    <span className="block text-xs text-muted">{d.recorded_by ?? '—'}</span>
                  </th>
                  <td className={TD}>
                    <Tag kind={d.kind === 'milling' ? 'info' : 'ok'}>
                      {d.kind === 'milling' ? 'Milled' : 'Received'}
                    </Tag>
                    {d.from_site ? (
                      <span className="mt-1 block text-xs text-muted">from {d.from_site}</span>
                    ) : null}
                    {d.note ? (
                      <span className="mt-1 block text-xs text-muted">{d.note}</span>
                    ) : null}
                  </td>
                  <td className={`${TD} text-xs`}>
                    {d.lines.map((l, i) => (
                      <span key={i} className="block">
                        {l.grade_name ?? 'Not by grade'}: {kilos(l.kg)}
                      </span>
                    ))}
                  </td>
                  <td className={TD}>{kilos(d.input_kg)}</td>
                  <td className={TD}>{kilos(d.output_kg)}</td>
                  <td className={TD}>
                    {d.cancelled_at ? (
                      <>
                        <Tag kind="danger">Cancelled</Tag>
                        <span className="mt-1 block text-xs text-muted">{d.cancel_reason}</span>
                      </>
                    ) : (
                      <>
                        {result.short ? <Tag kind="warn">{result.text}</Tag> : result.text}
                        {mayCorrect ? (
                          <span className="mt-1 block">
                            <Button size="sm" variant="ghost" onPress={() => setWrong(d)}>
                              Cancel
                              <span className="sr-only">
                                {' '}
                                the record of {new Date(d.recorded_at).toLocaleString()}
                              </span>
                            </Button>
                          </span>
                        ) : null}
                      </>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </Table>
      )}
      {wrong ? (
        <CancelModal
          title={wrong.kind === 'milling' ? 'Cancel this weighing' : 'Cancel this receipt'}
          detail={
            wrong.kind === 'milling'
              ? 'The green coffee leaves stock and the parchment returns. Whoever recorded it cannot cancel it.'
              : 'The coffee leaves stock and the transfer waits to be received again. Whoever recorded it cannot cancel it.'
          }
          path={`/dry-mill/documents/${wrong.id}/cancel`}
          onClose={() => setWrong(null)}
          onDone={() => {
            setWrong(null);
            onChanged();
          }}
        />
      ) : null}
    </div>
  );
}
