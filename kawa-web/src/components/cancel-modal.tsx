'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { errorMessage } from '@/lib/problem';

/** Cancels a record that was wrong, with the reason. The record stays, marked as cancelled. */
export function CancelModal({
  title,
  detail,
  path,
  onClose,
  onDone,
}: {
  title: string;
  /** What cancelling will undo. */
  detail: string;
  path: string;
  onClose: () => void;
  onDone: () => void;
}) {
  const [reason, setReason] = useState('');
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    if (!reason.trim()) {
      setFailure('Say why it is cancelled.');
      return;
    }
    setBusy(true);
    setFailure('');
    try {
      await api.post(path, { reason: reason.trim() });
      onDone();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal label={title} onClose={onClose} error={failure} size="md">
      <ModalBody title={title}>
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted">{detail}</p>
          <label className="text-sm text-ink">
            Reason
            <input
              className="w-full rounded-field border border-line bg-white px-3 py-2 text-sm"
              maxLength={300}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </label>
          <div className="flex gap-2">
            <Button variant="danger" busy={busy} onPress={() => void submit()}>
              Cancel the record
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Keep it
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}
