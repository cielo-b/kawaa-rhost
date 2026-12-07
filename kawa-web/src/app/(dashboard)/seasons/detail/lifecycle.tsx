'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner } from '@/components/ui/layout';
import { api } from '@/lib/api';
import type { Session } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { blockingSites, seasonActions } from '@/lib/seasons';
import { useSession } from '@/lib/session';

/** The transitions a season can make, each a POST that answers with the season. */
type Action = 'open' | 'start-closing' | 'close' | 'reopen';

/**
 * Moving a season through its life: open it, stop it taking deliveries, close
 * it, or reopen it.
 *
 * Every one of these changes what the phones in the field are allowed to do, so
 * each is confirmed rather than fired from a bare button, and the two the API
 * requires a reason for ask for one. Only the transitions the API would accept
 * are offered (see `seasonActions`), so a button here is a button that works.
 */
export function Lifecycle({ season, onChanged }: { season: Session; onChanged: () => void }) {
  const user = useSession();
  const can = seasonActions(season, user);

  const [asking, setAsking] = useState<Action | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');

  const stillOpen = blockingSites(season);

  const run = async (action: Action, reason: string) => {
    // The API requires a reason for a reopen and answers 422 without one;
    // asking here keeps the confirmation open instead of losing what was typed.
    if (action === 'reopen' && reason.trim() === '') {
      setFailure('Say why the season is being reopened. It goes in the season’s history.');
      return;
    }
    setBusy(true);
    setFailure('');
    try {
      await api.post<Session>(
        `/sessions/${season.id}/${action}`,
        reason.trim() ? { reason: reason.trim() } : {},
      );
      setAsking(null);
      onChanged();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const ask = (action: Action) => {
    setFailure('');
    setAsking(action);
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap gap-2">
        {can.open ? <Button onPress={() => ask('open')}>Open season</Button> : null}
        {can.startClosing ? (
          <Button variant="secondary" onPress={() => ask('start-closing')}>
            Start closing
          </Button>
        ) : null}
        {can.close ? (
          <Button variant="danger" disabled={stillOpen.length > 0} onPress={() => ask('close')}>
            Close season
          </Button>
        ) : null}
        {can.reopen ? (
          <Button variant="secondary" onPress={() => ask('reopen')}>
            Reopen season
          </Button>
        ) : null}
      </div>

      {can.close && stillOpen.length > 0 ? (
        <Banner kind="warn">
          {`Close these sites first: ${stillOpen.map((s) => s.facility_name).join(', ')}.`}
        </Banner>
      ) : null}

      {asking === 'open' ? (
        <Confirm
          title="Open this season?"
          detail={
            season.sites.length === 0
              ? 'This season has no sites, so no one will be able to record a delivery. Add the collection sites first.'
              : 'Its sites start buying coffee. Any site already open in another season will be refused — a site buys in one season at a time. Make sure every grade has an approved price, or agents will be blocked at the scale.'
          }
          confirmLabel="Open season"
          busy={busy}
          onConfirm={(reason) => void run('open', reason)}
          onCancel={() => setAsking(null)}
        />
      ) : null}

      {asking === 'start-closing' ? (
        <Confirm
          title="Start closing this season?"
          detail="Deliveries already recorded are unaffected; this is the signal to wind the season down before closing it site by site."
          confirmLabel="Start closing"
          busy={busy}
          onConfirm={(reason) => void run('start-closing', reason)}
          onCancel={() => setAsking(null)}
        />
      ) : null}

      {asking === 'close' ? (
        <Confirm
          title="Close this season for good?"
          detail="No more coffee can be bought in it. Reopening it later is possible but is recorded in the season’s history."
          confirmLabel="Close season"
          danger
          busy={busy}
          onConfirm={(reason) => void run('close', reason)}
          onCancel={() => setAsking(null)}
        />
      ) : null}

      {asking === 'reopen' ? (
        <Confirm
          title="Reopen this season?"
          detail="It goes back to open and the count of reopenings rises. Auditors see this, so say why."
          confirmLabel="Reopen season"
          reasonLabel="Why is it being reopened?"
          busy={busy}
          onConfirm={(reason) => void run('reopen', reason)}
          onCancel={() => setAsking(null)}
        />
      ) : null}

      {failure ? <Banner kind="danger">{failure}</Banner> : null}
    </div>
  );
}
