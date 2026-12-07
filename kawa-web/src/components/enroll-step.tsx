'use client';

import Image from 'next/image';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading } from '@/components/ui/layout';
import { pattern, required, useForm } from '@/lib/form';
import type { TwoFactorChallenge, TwoFactorSetup } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { backupCodesText, cleanCode } from '@/lib/two-factor';

/**
 * Sign-in for someone whose administrator requires two-step sign-in and who has not set it up. There
 * is no session yet: the password already earned a challenge, which stands in for it here. They scan
 * the picture, prove the app works with a code, save their backup codes, and only then are let in.
 */
export function EnrollStep({
  challenge,
  onSignedIn,
  onRestart,
}: {
  challenge: TwoFactorChallenge;
  onSignedIn: () => void;
  onRestart: (why: string) => void;
}) {
  const session = useSession();
  const [done, setDone] = useState<{ codes: string[]; start: () => Promise<unknown> } | null>(null);

  const setup = useResource<TwoFactorSetup | null>(
    () => session.enrollSetup(challenge.challenge_token),
    null,
    [challenge.challenge_token],
  );

  if (done) {
    return <SaveCodes codes={done.codes} onContinue={() => done.start().then(onSignedIn)} />;
  }
  if (setup.isLoading) return <Loading label="Preparing…" />;
  if (setup.error || !setup.value) {
    return (
      <Card>
        <Banner kind="danger">{errorMessage(setup.error)}</Banner>
        <div className="mt-4">
          <Button onPress={() => onRestart('')}>Back to sign in</Button>
        </div>
      </Card>
    );
  }
  return (
    <Scan
      setup={setup.value}
      challengeToken={challenge.challenge_token}
      onEnabled={setDone}
      onRestart={onRestart}
    />
  );
}

function Scan({
  setup,
  challengeToken,
  onEnabled,
  onRestart,
}: {
  setup: TwoFactorSetup;
  challengeToken: string;
  onEnabled: (done: { codes: string[]; start: () => Promise<unknown> }) => void;
  onRestart: (why: string) => void;
}) {
  const session = useSession();
  const [failure, setFailure] = useState('');

  const form = useForm({
    initial: { code: '' },
    rules: {
      code: [
        required('Enter the six digits from your app.'),
        pattern(/^\d{6}$/, 'The code is six digits.'),
      ],
    },
    onSubmit: async ({ code }) => {
      setFailure('');
      try {
        const result = await session.enrollEnable(challengeToken, code);
        onEnabled({ codes: result.backupCodes, start: result.start });
        return;
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) {
          onRestart(errorMessage(e));
          return;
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
    <Card>
      <h1 className="mb-1 text-lg font-bold text-ink">Set up two-step sign-in</h1>
      <p className="mb-4 text-sm text-muted">
        Your administrator requires it before you can sign in. Add Kawaa to an authenticator app,
        then type the six digits it shows.
      </p>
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
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <Button type="submit" busy={form.submitting} block>
          Turn on and sign in
        </Button>
      </form>
      <button
        type="button"
        className="mt-4 text-sm text-muted underline"
        onClick={() => onRestart('')}
      >
        Use a different account
      </button>
    </Card>
  );
}

function SaveCodes({ codes, onContinue }: { codes: string[]; onContinue: () => Promise<unknown> }) {
  const [saved, setSaved] = useState(false);
  const [working, setWorking] = useState(false);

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
    <Card>
      <h1 className="mb-3 text-lg font-bold text-ink">Two-step sign-in is on</h1>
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
        <Button
          busy={working}
          onPress={() => {
            setWorking(true);
            void onContinue().finally(() => setWorking(false));
          }}
        >
          {saved ? 'Continue' : 'I have saved them'}
        </Button>
      </div>
    </Card>
  );
}
