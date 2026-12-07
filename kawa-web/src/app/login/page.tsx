'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';

import { AuthShell } from '@/components/auth-shell';
import { EnrollStep } from '@/components/enroll-step';
import { RequireSignedOut } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { pattern, required, useForm } from '@/lib/form';
import { NOTICE_KEY } from '@/lib/idle';
import type { TwoFactorChallenge } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useSession } from '@/lib/session';
import { cleanBackupCode, cleanCode } from '@/lib/two-factor';

export default function LoginPage() {
  return (
    <RequireSignedOut>
      <Login />
    </RequireSignedOut>
  );
}

/** Where the user was headed before the session ended, if anywhere safe. */
function returnTo(): string {
  if (typeof window === 'undefined') return '/';
  const to = new URLSearchParams(window.location.search).get('returnTo');
  return to && to.startsWith('/') && !to.startsWith('//') && !to.startsWith('/login') ? to : '/';
}

/**
 * A message left for the sign-in page, such as being signed out for inactivity. Read once: the page
 * only renders on the client (after the session is checked), so reading storage here is safe.
 */
function takeNotice(): string {
  try {
    const text = sessionStorage.getItem(NOTICE_KEY) ?? '';
    sessionStorage.removeItem(NOTICE_KEY);
    return text;
  } catch {
    return '';
  }
}

function Login() {
  const router = useRouter();
  /** Set once the password was right but a code is still needed. */
  const [challenge, setChallenge] = useState<TwoFactorChallenge | null>(null);
  /** Why the sign-in went back to the password, when it had to. */
  const [notice, setNotice] = useState(takeNotice);

  const leave = () => router.replace(returnTo());

  return (
    <AuthShell
      footer={
        <p>
          Field agents and transporters use the Kawaa app on their phone, not this dashboard.{' '}
          <Link href="/install" className="font-semibold text-brand-dark underline">
            Get the app
          </Link>
        </p>
      }
    >
      {challenge?.setup_required ? (
        <EnrollStep
          challenge={challenge}
          onSignedIn={leave}
          onRestart={(why) => {
            setNotice(why);
            setChallenge(null);
          }}
        />
      ) : challenge ? (
        <CodeStep
          challenge={challenge}
          onSignedIn={leave}
          onRestart={(why) => {
            setNotice(why);
            setChallenge(null);
          }}
        />
      ) : (
        <PasswordStep notice={notice} onSignedIn={leave} onChallenge={setChallenge} />
      )}
    </AuthShell>
  );
}

function PasswordStep({
  notice,
  onSignedIn,
  onChallenge,
}: {
  notice: string;
  onSignedIn: () => void;
  onChallenge: (challenge: TwoFactorChallenge) => void;
}) {
  const session = useSession();

  /** A message about the sign-in itself, rather than about one field. */
  const [failure, setFailure] = useState(notice);

  const form = useForm({
    initial: { identifier: '', password: '' },
    rules: {
      identifier: [required('Enter your phone number or email.')],
      password: [required('Enter your password.')],
    },
    onSubmit: async ({ identifier, password }) => {
      setFailure('');
      try {
        const outcome = await session.signIn(identifier, password);
        if (outcome.kind === 'two-factor') {
          onChallenge(outcome.challenge);
          return;
        }
        if (!outcome.me) {
          setFailure('Signed in, but your account is not set up yet. Ask your administrator.');
          return;
        }
        onSignedIn();
        return;
      } catch (e) {
        // Wrong password is about the pair, not one field, so it goes in the
        // banner; anything the server blamed on a field goes on that field.
        if (e instanceof ApiError && e.fields.length) {
          return e.fields.map((fe) => ({
            kind: 'server',
            message: fe.message,
            field: fe.field === 'password' ? ('password' as const) : ('identifier' as const),
          }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card>
      <div className="px-1 py-3 sm:px-3">
        <h1 className="text-2xl font-extrabold tracking-tight text-ink">Welcome back</h1>
        <p className="mt-1 mb-7 text-sm text-muted">
          Sign in with the phone number or email your cooperative registered.
        </p>

        <form onSubmit={form.submit} className="flex flex-col gap-5" noValidate>
          <TextField
            field={form.field('identifier')}
            label="Phone number or email"
            autoComplete="username"
            placeholder="0788123456"
          />
          <TextField
            field={form.field('password')}
            label="Password"
            type="password"
            autoComplete="current-password"
            revealable
          />

          {failure ? <Banner kind="danger">{failure}</Banner> : null}

          <Button type="submit" busy={form.submitting} block>
            Sign in
          </Button>
        </form>
      </div>
    </Card>
  );
}

/**
 * The second step for someone who turned on two-factor sign-in: the six digits
 * from their authenticator app, or one of the backup codes they were given.
 */
function CodeStep({
  challenge,
  onSignedIn,
  onRestart,
}: {
  challenge: TwoFactorChallenge;
  onSignedIn: () => void;
  onRestart: (why: string) => void;
}) {
  const session = useSession();
  const [backup, setBackup] = useState(false);
  const [failure, setFailure] = useState('');

  const form = useForm({
    initial: { code: '' },
    rules: {
      code: backup
        ? [required('Enter a backup code.')]
        : [
            required('Enter the six digits from your app.'),
            pattern(/^\d{6}$/, 'The code is six digits.'),
          ],
    },
    onSubmit: async ({ code }) => {
      setFailure('');
      try {
        await session.verifyTwoFactor(
          challenge.challenge_token,
          backup ? { backup_code: cleanBackupCode(code) } : { code },
        );
        onSignedIn();
        return;
      } catch (e) {
        // A wrong code can be tried again; an expired or used-up challenge cannot,
        // so that goes back to the password with the reason.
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
      <h1 className="mb-1 text-lg font-bold text-ink">Two-step sign-in</h1>
      <p className="mb-5 text-sm text-muted">
        {backup
          ? 'Enter one of your backup codes. Each works once.'
          : 'Enter the six digits shown in your authenticator app.'}
      </p>

      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <TextField
          // Remount on switching, so the other kind of code does not carry over.
          key={backup ? 'backup' : 'code'}
          field={{
            ...code,
            setValue: (v) => code.setValue(backup ? v : cleanCode(v)),
          }}
          label={backup ? 'Backup code' : 'Code'}
          inputMode={backup ? 'text' : 'numeric'}
          autoComplete={backup ? 'off' : 'one-time-code'}
          placeholder={backup ? 'A1B2C-3D4E5' : '123456'}
        />

        {failure ? <Banner kind="danger">{failure}</Banner> : null}

        <Button type="submit" busy={form.submitting} block>
          Verify and sign in
        </Button>
      </form>

      <div className="mt-4 flex flex-col items-start gap-2 text-sm">
        <button
          type="button"
          className="font-semibold text-brand-dark underline"
          onClick={() => {
            setBackup((b) => !b);
            code.setValue('');
            setFailure('');
          }}
        >
          {backup ? 'Use my authenticator app' : 'Use a backup code instead'}
        </button>
        <button type="button" className="text-muted underline" onClick={() => onRestart('')}>
          Use a different account
        </button>
      </div>
    </Card>
  );
}
