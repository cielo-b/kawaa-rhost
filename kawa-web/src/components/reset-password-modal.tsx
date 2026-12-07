'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { minLength, required, useForm } from '@/lib/form';
import type { Member } from '@/lib/models';
import { errorMessage } from '@/lib/problem';

/** Sets a new password for somebody who has forgotten theirs. */
export function ResetPasswordModal({
  member,
  onClose,
  onDone,
}: {
  member: Pick<Member, 'id' | 'full_name'>;
  onClose: () => void;
  onDone: () => void;
}) {
  const [failure, setFailure] = useState('');
  const form = useForm({
    initial: { password: '', again: '' },
    rules: {
      password: [required('Give them a new password.'), minLength(8, 'Use at least 8 characters.')],
      again: [required('Type it again.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (v.password !== v.again) {
        return { kind: 'invalid', message: 'The two do not match.', field: 'again' as const };
      }
      try {
        await api.post(`/members/${member.id}/password`, { password: v.password });
        onDone();
      } catch (e) {
        setFailure(errorMessage(e));
      }
      return;
    },
  });

  return (
    <Modal
      label={`Reset password for ${member.full_name}`}
      onClose={onClose}
      error={failure}
      size="md"
    >
      <ModalBody title={`Reset password for ${member.full_name}`}>
        <form onSubmit={form.submit} noValidate className="flex flex-col gap-4">
          <p className="text-sm text-muted">
            They are signed out everywhere, and any lock is cleared. Give them the new password
            yourself, and ask them to change it under My account.
          </p>
          <TextField
            field={form.field('password')}
            label="New password"
            type="password"
            autoComplete="new-password"
            hint="At least 8 characters."
          />
          <TextField
            field={form.field('again')}
            label="New password again"
            type="password"
            autoComplete="new-password"
          />
          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Reset password
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      </ModalBody>
    </Modal>
  );
}
