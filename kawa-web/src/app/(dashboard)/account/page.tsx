'use client';

import Image from 'next/image';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { minLength, pattern, required, useForm } from '@/lib/form';
import type { TwoFactorEnabled, TwoFactorSetup, TwoFactorStatus } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { backupCodesText, cleanBackupCode, cleanCode } from '@/lib/two-factor';

/**
 * The signed-in user's own account: their password, and two-step sign-in with an
 * authenticator app, which each person turns on for themselves.
 */
export default function AccountPage() {
  const session = useSession();
  const status = useResource<TwoFactorStatus | null>(
    () => api.get<TwoFactorStatus>('/auth/2fa'),
    null,
    [],
  );
  /** Which dialog is open. */
  const [dialog, setDialog] = useState<'on' | 'off' | null>(null);

  const close = () => {
    setDialog(null);
    status.reload();
  };

  return (
    <>
      <PageHeader
        title="My account"
        subtitle={`${session.user?.full_name ?? ''} · ${session.user?.phone || session.user?.email || ''}`}
      />

      <div className="mb-5">
        <ChangePassword />
      </div>

      <Card heading="Two-step sign-in">
        <p className="mb-4 text-sm text-muted">
          Adds a six-digit code from an authenticator app (Google Authenticator, Microsoft
          Authenticator, Authy) to your password, so a stolen password alone cannot sign in as you.
          It applies to this dashboard; the field app signs in with a password as before.
        </p>

        {status.isLoading ? (
          <Loading label="Checking…" />
        ) : status.error ? (
          <Banner kind="danger">{errorMessage(status.error)}</Banner>
        ) : status.value?.enabled ? (
          <div className="flex flex-col items-start gap-3">
            <p className="text-sm">
              <Tag kind="ok">On</Tag>{' '}
              <span className="text-muted">
                {status.value.backup_codes_remaining} backup{' '}
                {status.value.backup_codes_remaining === 1 ? 'code' : 'codes'} left.
              </span>
            </p>
            <Button variant="ghost" onPress={() => setDialog('off')}>
              Turn off
            </Button>
          </div>
        ) : (
          <div className="flex flex-col items-start gap-3">
            <p className="text-sm">
              <Tag kind="warn">Off</Tag>
            </p>
            <Button onPress={() => setDialog('on')}>Turn on</Button>
          </div>
        )}
      </Card>

      {dialog === 'on' ? <TurnOn onClose={close} /> : null}
      {dialog === 'off' ? <TurnOff onClose={close} /> : null}
    </>
  );
}

/**
 * Changing your own password. The card only offers the button; the form opens in a dialog, as other
 * forms that appear on a button press do. The API asks for the current password and signs every other
 * login of yours out; this one stays.
 */
function ChangePassword() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Card heading="Password">
        <p className="mb-4 text-sm text-muted">
          Choose a new password whenever you like. You stay signed in here; anywhere else you are
          signed in is signed out.
        </p>
        <Button variant="ghost" onPress={() => setOpen(true)}>
          Change password
        </Button>
      </Card>
      {open ? <ChangePasswordDialog onClose={() => setOpen(false)} /> : null}
    </>
  );
}

function ChangePasswordDialog({ onClose }: { onClose: () => void }) {
  const [failure, setFailure] = useState('');
  const form = useForm({
    initial: { current: '', next: '', confirm: '' },
    rules: {
      current: [required('Enter your current password.')],
      next: [required('Enter a new password.'), minLength(8, 'Use at least 8 characters.')],
      confirm: [required('Type the new password again.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      if (v.next !== v.confirm) {
        return {
          kind: 'match',
          message: 'The two new passwords are not the same.',
          field: 'confirm' as const,
        };
      }
      try {
        await api.post('/auth/password', { current_password: v.current, new_password: v.next });
        onClose();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.code === 'incorrect_password') {
          return { kind: 'server', message: errorMessage(e), field: 'current' as const };
        }
        if (e instanceof ApiError && e.code === 'password_unchanged') {
          return { kind: 'server', message: errorMessage(e), field: 'next' as const };
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Modal label="Change password" size="md" error={failure} onClose={onClose}>
      <ModalBody title="Change password">
        <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
          <TextField
            field={form.field('current')}
            label="Current password"
            type="password"
            autoComplete="current-password"
          />
          <TextField
            field={form.field('next')}
            label="New password"
            type="password"
            autoComplete="new-password"
            hint="At least 8 characters."
          />
          <TextField
            field={form.field('confirm')}
            label="New password again"
            type="password"
            autoComplete="new-password"
          />
          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Change password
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

/**
 * Three steps in one dialog: the password, then scanning and proving the app
 * works, then the backup codes. Nothing is switched on until the second step
 * succeeds, so closing early leaves sign-in exactly as it was.
 */
function TurnOn({ onClose }: { onClose: () => void }) {
  const [setup, setSetup] = useState<TwoFactorSetup | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [failure, setFailure] = useState('');

  return (
    <Modal label="Turn on two-step sign-in" size="md" error={failure} onClose={onClose}>
      {codes ? (
        <BackupCodes codes={codes} onDone={onClose} />
      ) : setup ? (
        <Scan setup={setup} onFailure={setFailure} onEnabled={setCodes} />
      ) : (
        <AskPassword onFailure={setFailure} onSetup={setSetup} onCancel={onClose} />
      )}
    </Modal>
  );
}

function AskPassword({
  onSetup,
  onFailure,
  onCancel,
}: {
  onSetup: (setup: TwoFactorSetup) => void;
  onFailure: (message: string) => void;
  onCancel: () => void;
}) {
  const form = useForm({
    initial: { password: '' },
    rules: { password: [required('Enter your password.')] },
    onSubmit: async ({ password }) => {
      onFailure('');
      try {
        onSetup(await api.post<TwoFactorSetup>('/auth/2fa/setup', { password }));
        return;
      } catch (e) {
        if (e instanceof ApiError && e.code === 'incorrect_password') {
          return { kind: 'server', message: errorMessage(e), field: 'password' as const };
        }
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <ModalBody title="Turn on two-step sign-in">
      <p className="mb-4 text-sm text-muted">Confirm it is you first.</p>
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <TextField
          field={form.field('password')}
          label="Your password"
          type="password"
          autoComplete="current-password"
        />
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Continue
          </Button>
          <Button variant="ghost" onPress={onCancel}>
            Cancel
          </Button>
        </div>
      </form>
    </ModalBody>
  );
}

function Scan({
  setup,
  onEnabled,
  onFailure,
}: {
  setup: TwoFactorSetup;
  onEnabled: (codes: string[]) => void;
  onFailure: (message: string) => void;
}) {
  const form = useForm({
    initial: { code: '' },
    rules: {
      code: [
        required('Enter the six digits from your app.'),
        pattern(/^\d{6}$/, 'The code is six digits.'),
      ],
    },
    onSubmit: async ({ code }) => {
      onFailure('');
      try {
        const done = await api.post<TwoFactorEnabled>('/auth/2fa/enable', { code });
        onEnabled(done.backup_codes);
        return;
      } catch (e) {
        if (e instanceof ApiError && e.code === 'invalid_two_factor_code') {
          return { kind: 'server', message: errorMessage(e), field: 'code' as const };
        }
        onFailure(errorMessage(e));
        return;
      }
    },
  });
  const code = form.field('code');

  return (
    <ModalBody title="Scan this with your app">
      <ol className="mb-4 list-decimal pl-5 text-sm text-muted">
        <li>Open your authenticator app and add an account by scanning the picture.</li>
        <li>Type the six digits it shows below, to prove it works.</li>
      </ol>
      <div className="mb-3 flex justify-center">
        <Image
          unoptimized
          src={setup.qr_code_data_url}
          alt="QR code to add Kawaa to your authenticator app"
          width={200}
          height={200}
        />
      </div>
      <details className="mb-4 text-sm">
        <summary className="cursor-pointer font-semibold text-brand-dark">
          Cannot scan? Type the key instead
        </summary>
        <p className="mt-2 break-all rounded-field bg-brand-soft/50 p-2 font-mono text-ink">
          {setup.secret}
        </p>
      </details>
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <TextField
          field={{ ...code, setValue: (v) => code.setValue(cleanCode(v)) }}
          label="Code from the app"
          inputMode="numeric"
          autoComplete="one-time-code"
          placeholder="123456"
        />
        <div>
          <Button type="submit" busy={form.submitting}>
            Turn on
          </Button>
        </div>
      </form>
    </ModalBody>
  );
}

function BackupCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const [saved, setSaved] = useState(false);

  const download = () => {
    const url = URL.createObjectURL(new Blob([backupCodesText(codes)], { type: 'text/plain' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = 'kawaa-backup-codes.txt';
    a.click();
    URL.revokeObjectURL(url);
    setSaved(true);
  };

  return (
    <ModalBody title="Two-step sign-in is on">
      <Banner kind="warn">
        Save these backup codes now. They are shown only this once. If you lose your phone, each one
        signs you in a single time.
      </Banner>
      <ul className="my-4 grid grid-cols-2 gap-2 font-mono text-sm text-ink">
        {codes.map((c) => (
          <li key={c} className="rounded-field bg-brand-soft/50 px-3 py-1.5">
            {c}
          </li>
        ))}
      </ul>
      <div className="flex gap-2">
        <Button variant="ghost" onPress={download}>
          Download as a file
        </Button>
        <Button onPress={onDone}>{saved ? 'Done' : 'I have saved them'}</Button>
      </div>
    </ModalBody>
  );
}

function TurnOff({ onClose }: { onClose: () => void }) {
  const [backup, setBackup] = useState(false);
  const [failure, setFailure] = useState('');

  const form = useForm({
    initial: { password: '', code: '' },
    rules: {
      password: [required('Enter your password.')],
      code: backup
        ? [required('Enter a backup code.')]
        : [
            required('Enter the six digits from your app.'),
            pattern(/^\d{6}$/, 'The code is six digits.'),
          ],
    },
    onSubmit: async ({ password, code }) => {
      setFailure('');
      try {
        await api.post('/auth/2fa/disable', {
          password,
          ...(backup ? { backup_code: cleanBackupCode(code) } : { code }),
        });
        onClose();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.code === 'incorrect_password') {
          return { kind: 'server', message: errorMessage(e), field: 'password' as const };
        }
        if (e instanceof ApiError && e.code === 'invalid_two_factor_code') {
          return { kind: 'server', message: errorMessage(e), field: 'code' as const };
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });
  const code = form.field('code');

  return (
    <Modal label="Turn off two-step sign-in" size="md" error={failure} onClose={onClose}>
      <ModalBody title="Turn off two-step sign-in">
        <p className="mb-4 text-sm text-muted">
          Your password alone will be enough to sign in again. You need your password and a current
          code to do this.
        </p>
        <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
          <TextField
            field={form.field('password')}
            label="Your password"
            type="password"
            autoComplete="current-password"
          />
          <TextField
            key={backup ? 'backup' : 'code'}
            field={{ ...code, setValue: (v) => code.setValue(backup ? v : cleanCode(v)) }}
            label={backup ? 'Backup code' : 'Code from the app'}
            inputMode={backup ? 'text' : 'numeric'}
            autoComplete="off"
            placeholder={backup ? 'A1B2C-3D4E5' : '123456'}
          />
          <button
            type="button"
            className="self-start text-sm font-semibold text-brand-dark underline"
            onClick={() => {
              setBackup((b) => !b);
              code.setValue('');
            }}
          >
            {backup ? 'Use my authenticator app' : 'Use a backup code instead'}
          </button>
          <div className="flex gap-2">
            <Button type="submit" variant="danger" busy={form.submitting}>
              Turn off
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
