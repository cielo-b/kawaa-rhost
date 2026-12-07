'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import type { SecuritySettings } from '@/lib/models';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function SecurityPage() {
  return (
    <Guard adminTier>
      <Security />
    </Guard>
  );
}

const FIELDS = ['idle_timeout_minutes', 'max_failed_logins', 'lockout_minutes'] as const;

/**
 * Sign-in rules for the whole platform: signing people out when they are inactive, locking an
 * account after too many wrong passwords, and whether the phone app may set its server address. Either administrator tier may read it; only the system
 * tier may change it, which the API enforces and this page shows by leaving the form read-only.
 */
function Security() {
  const session = useSession();
  const canChange = session.adminLevel === 'system';
  const settings = useResource<SecuritySettings | null>(
    () => api.get<SecuritySettings>('/platform/security-settings'),
    null,
    [],
  );

  return (
    <>
      <PageHeader
        title="Security"
        subtitle="How long a signed-in person may sit idle, when a wrong password locks an account, and what the phone app offers at sign-in. Applies to everyone on the platform."
      />
      {settings.isLoading ? (
        <Loading label="Loading…" />
      ) : settings.error || !settings.value ? (
        <Banner kind="danger">{errorMessage(settings.error)}</Banner>
      ) : (
        <SettingsForm
          // Mounted once the values are known: useForm reads its initial values once.
          settings={settings.value}
          canChange={canChange}
          onSaved={settings.reload}
        />
      )}
    </>
  );
}

function SettingsForm({
  settings,
  canChange,
  onSaved,
}: {
  settings: SecuritySettings;
  canChange: boolean;
  onSaved: () => void;
}) {
  const [failure, setFailure] = useState('');
  const [appServerChoice, setAppServerChoice] = useState(settings.app_server_choice);
  const form = useForm({
    initial: {
      idle_timeout_minutes: String(settings.idle_timeout_minutes),
      max_failed_logins: String(settings.max_failed_logins),
      lockout_minutes: String(settings.lockout_minutes),
    },
    rules: {
      idle_timeout_minutes: [required('Enter a number of minutes, or 0 to turn it off.')],
      max_failed_logins: [required('Enter a number, or 0 to turn it off.')],
      lockout_minutes: [required('Enter a number of minutes.')],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.put<SecuritySettings>('/platform/security-settings', {
          idle_timeout_minutes: Number(v.idle_timeout_minutes),
          max_failed_logins: Number(v.max_failed_logins),
          lockout_minutes: Number(v.lockout_minutes),
          app_server_choice: appServerChoice,
        });
        onSaved();
        return;
      } catch (e) {
        if (e instanceof ApiError && e.fields.length) {
          return e.fields
            .filter((fe) => (FIELDS as readonly string[]).includes(fe.field))
            .map((fe) => ({
              kind: 'server',
              message: fe.message,
              field: fe.field as (typeof FIELDS)[number],
            }));
        }
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <form onSubmit={form.submit} className="flex max-w-2xl flex-col gap-5" noValidate>
      {!canChange ? (
        <Banner kind="info">Only a system administrator can change these. You can see them.</Banner>
      ) : null}

      <Card heading="Inactivity">
        <p className="mb-4 text-sm text-muted">
          Someone who does nothing for this long is signed out. A minute before, they are asked if
          they are still there. Use 0 to never sign anyone out for being idle.
        </p>
        <TextField
          field={form.field('idle_timeout_minutes')}
          label="Sign out after (minutes)"
          type="number"
          inputMode="numeric"
          hint="0 is off, otherwise 5 to 1440."
          disabled={!canChange}
        />
      </Card>

      <Card heading="Wrong passwords">
        <p className="mb-4 text-sm text-muted">
          After this many wrong passwords in a row an account is locked, and refuses even the right
          password until the time is up. Use 0 for no lockout.
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            field={form.field('max_failed_logins')}
            label="Lock after (wrong passwords)"
            type="number"
            inputMode="numeric"
            hint="0 is off, otherwise 3 to 20."
            disabled={!canChange}
          />
          <TextField
            field={form.field('lockout_minutes')}
            label="Locked for (minutes)"
            type="number"
            inputMode="numeric"
            hint="1 to 1440."
            disabled={!canChange}
          />
        </div>
      </Card>

      <Card heading="Phone app">
        <label className="flex items-start gap-3">
          <input
            type="checkbox"
            className="mt-1 size-4 shrink-0 accent-[var(--color-brand)]"
            checked={appServerChoice}
            onChange={(e) => setAppServerChoice(e.target.checked)}
            disabled={!canChange}
          />
          <span>
            <span className="block text-sm font-semibold text-ink">
              Let people set the server address when signing in
            </span>
            <span className="block text-sm text-muted">
              Adds a server address (IP) field to the phone app&apos;s sign-in screen. A phone picks
              up a change the next time it shows that screen while it can reach its server. A phone
              that has never reached the app&apos;s built-in server shows the field even when this
              is off.
            </span>
          </span>
        </label>
      </Card>

      <p className="text-sm text-muted">
        Saved in the server&apos;s .env file (KAWAA_IDLE_TIMEOUT_MINUTES, KAWAA_MAX_FAILED_LOGINS,
        KAWAA_LOCKOUT_MINUTES and KAWAA_APP_SERVER_CHOICE), and used straight away.
      </p>

      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      {canChange ? (
        <div>
          <Button type="submit" busy={form.submitting}>
            Save
          </Button>
        </div>
      ) : null}
    </form>
  );
}
