'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import type { Organization } from '@/lib/models';
import { approvalsLine } from '@/lib/pricing';
import { errorMessage } from '@/lib/problem';

/** 0 to 10 other people, worded so the number reads as what it means. */
const CHOICES = Array.from({ length: 11 }, (_, n) => ({
  value: String(n),
  label:
    n === 0
      ? 'No one — whoever sets a price may approve it'
      : n === 1
        ? 'One other person'
        : `${n} other people`,
}));

/**
 * How many other people must approve a price before it takes effect. The cooperative sets this for
 * itself; it is recorded in the audit log with the reason given.
 */
export function PriceApprovals({ required, onSaved }: { required: number; onSaved: () => void }) {
  const [open, setOpen] = useState(false);
  const [choice, setChoice] = useState(String(required));
  const [reason, setReason] = useState('');
  const [failure, setFailure] = useState('');
  const [saving, setSaving] = useState(false);

  const close = () => {
    setOpen(false);
    setFailure('');
  };

  const save = async () => {
    setFailure('');
    setSaving(true);
    try {
      await api.put<Organization>('/price-approval', {
        approvals: Number(choice),
        ...(reason.trim() ? { reason: reason.trim() } : {}),
      });
      setOpen(false);
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <Card heading="Prices">
        <div className="flex flex-col gap-3">
          <p className="text-sm text-muted">
            How many people other than the one who sets a price must approve it. A price below the
            regulator&rsquo;s floor always needs a deliberate confirmation as well.
          </p>
          <p className="text-base font-semibold text-ink">{approvalsLine(required)}</p>
          <div>
            <Button
              variant="secondary"
              onPress={() => {
                setChoice(String(required));
                setReason('');
                setOpen(true);
              }}
            >
              Change<span className="sr-only"> how many approve prices</span>
            </Button>
          </div>
        </div>
      </Card>

      {open ? (
        <Modal label="Who approves prices" size="md" error={failure} onClose={close}>
          <ModalBody title="Who approves prices">
            <div className="flex flex-col gap-4">
              <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
                Other people who must approve
                <Select value={choice} onChange={setChoice} options={CHOICES} search={false} />
              </label>
              {choice === '0' ? (
                <p className="text-sm text-muted">
                  Use this only where one person does both jobs. Nobody else sees a price before it
                  takes effect.
                </p>
              ) : null}
              <label className="flex flex-col gap-1 text-sm font-semibold text-ink">
                Reason (kept in the audit log)
                <input
                  value={reason}
                  onChange={(e) => setReason(e.target.value)}
                  maxLength={500}
                  className="rounded-field border border-line bg-white px-3 py-2 text-sm font-normal"
                />
              </label>
              <div className="flex gap-2">
                <Button
                  busy={saving}
                  disabled={Number(choice) === required}
                  onPress={() => void save()}
                >
                  Save
                </Button>
                <Button variant="ghost" onPress={close}>
                  Cancel
                </Button>
              </div>
            </div>
          </ModalBody>
        </Modal>
      ) : null}
    </>
  );
}
