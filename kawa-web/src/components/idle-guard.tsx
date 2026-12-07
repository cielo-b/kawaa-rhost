'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { NOTICE_KEY, idleState, readActivity, writeActivity, type IdleState } from '@/lib/idle';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

/** How often the clock is looked at, and how often activity is written down. */
const TICK_MS = 5_000;
const RECORD_MS = 5_000;
const EVENTS = ['pointerdown', 'keydown', 'scroll', 'touchstart'] as const;

/**
 * Signs the person out after the platform's idle time with no activity. A minute before, it asks
 * whether they are still there. The minutes are the platform's setting (a system administrator
 * sets them) and 0 turns it off. Mounted once inside the signed-in shell; it renders nothing until
 * the warning.
 */
export function IdleGuard() {
  const session = useSession();
  const router = useRouter();
  const timeout = useResource<number>(
    async () =>
      (await api.get<{ idle_timeout_minutes: number }>('/app/security')).idle_timeout_minutes,
    0,
    [],
  );
  const minutes = timeout.value;
  const [state, setState] = useState<IdleState>({ kind: 'active' });

  useEffect(() => {
    if (minutes <= 0) return;
    let last = readActivity(Date.now());
    let recorded = 0;
    writeActivity(last);

    const touch = () => {
      const now = Date.now();
      last = now;
      if (now - recorded > RECORD_MS) {
        recorded = now;
        writeActivity(now);
      }
    };
    for (const name of EVENTS) window.addEventListener(name, touch, { passive: true });

    const timer = setInterval(() => {
      // Another tab may have been the one in use.
      const next = idleState(Date.now(), readActivity(last), minutes);
      setState(next);
      if (next.kind === 'expired') {
        clearInterval(timer);
        try {
          sessionStorage.setItem(NOTICE_KEY, 'You were signed out after being inactive.');
        } catch {
          // The notice is a courtesy.
        }
        void session.signOut().then(() => router.replace('/login'));
      }
    }, TICK_MS);

    return () => {
      for (const name of EVENTS) window.removeEventListener(name, touch);
      clearInterval(timer);
    };
  }, [minutes, session, router]);

  if (state.kind !== 'warning' || minutes <= 0) return null;
  return (
    <Modal label="Still there?" size="md" onClose={() => writeActivity(Date.now())}>
      <ModalBody title="Are you still there?">
        <p className="mb-4 text-sm text-muted" role="status">
          You have not done anything for a while. For safety you will be signed out in about{' '}
          {state.secondsLeft} seconds.
        </p>
        <Button onPress={() => writeActivity(Date.now())}>Stay signed in</Button>
      </ModalBody>
    </Modal>
  );
}
