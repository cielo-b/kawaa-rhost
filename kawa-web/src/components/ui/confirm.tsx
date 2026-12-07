'use client';

import { useId, useState } from 'react';

import { Button } from './button';

export interface ConfirmProps {
  title: string;
  detail?: string;
  confirmLabel?: string;
  /** Set to ask for a reason, which is passed to `onConfirm`. */
  reasonLabel?: string;
  danger?: boolean;
  busy?: boolean;
  onConfirm: (reason: string) => void;
  onCancel: () => void;
}

/**
 * An inline confirmation for an action with consequences, optionally asking why.
 *
 * It is deliberately not a modal dialog: it appears in the row it belongs to, so
 * it is obvious what is about to be changed, and it needs no focus trapping to
 * stay accessible.
 */
export function Confirm({
  title,
  detail,
  confirmLabel = 'Confirm',
  reasonLabel,
  danger = false,
  busy = false,
  onConfirm,
  onCancel,
}: ConfirmProps) {
  const [reason, setReason] = useState('');
  const reasonId = useId();

  return (
    <div
      className="flex flex-col gap-3 rounded-field border border-warn/40 bg-warn-soft/50 p-4"
      role="group"
      aria-label={title}
    >
      <p className="text-sm font-semibold text-ink">{title}</p>
      {detail ? <p className="text-sm text-muted">{detail}</p> : null}
      {reasonLabel ? (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={reasonId} className="text-sm font-semibold text-ink">
            {reasonLabel}
          </label>
          <input
            id={reasonId}
            className="w-full rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </div>
      ) : null}
      <div className="flex gap-2">
        <Button
          variant={danger ? 'danger' : 'primary'}
          size="sm"
          busy={busy}
          onPress={() => onConfirm(reason)}
        >
          {confirmLabel}
        </Button>
        <Button variant="ghost" size="sm" disabled={busy} onPress={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
