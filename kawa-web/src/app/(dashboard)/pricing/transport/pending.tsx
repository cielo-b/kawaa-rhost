'use client';

import { useState } from 'react';

import { PricingApprovers } from '@/components/call-approvers';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Card } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { COFFEE_FORMS, TRANSPORT_LEGS, labelFor, type TransportRate } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useSession } from '@/lib/session';
import { describeRate, rateScope } from '@/lib/transport-rates';
import type { BoardNames } from '@/lib/use-names';

type Decision = 'approve' | 'reject' | 'withdraw';

/**
 * Transport rates waiting for a decision.
 *
 * Four-eyes applies here exactly as it does to a coffee price — the API refuses
 * an approval by the proposer — so this splits the queue the same way: other
 * people's to decide on, your own to withdraw. There is no below-floor
 * confirmation, because a regulator sets no floor on what a transporter is
 * paid.
 *
 * Nothing reaches this panel at all in an organization that has turned the
 * four-eyes rule off: a rate set there is already in force.
 *
 * It lives on the rates page rather than its own route: a cooperative sets a
 * handful of rates a season, not one per site and grade, so there is never
 * enough here to need a screen of its own.
 */
export function PendingRates({
  rates,
  names,
  onDecided,
}: {
  rates: TransportRate[];
  names: BoardNames;
  onDecided: () => void;
}) {
  const user = useSession();
  const canApprove = user.canOrgWide('pricing.approve');
  const canManage = user.can('transport.rates.manage');
  const userId = user.user?.id ?? null;

  const mine = rates.filter((r) => r.created_by === userId);
  const theirs = rates.filter((r) => r.created_by !== userId);

  return (
    <div className="flex flex-col gap-5">
      {theirs.length > 0 ? (
        <Queue
          heading="Transport rates waiting for your decision"
          rates={theirs}
          actions={canApprove ? ['approve', 'reject'] : []}
          note={
            canApprove
              ? undefined
              : 'Approving rates needs the pricing.approve permission, which you do not hold.'
          }
          names={names}
          onDecided={onDecided}
        />
      ) : null}
      {mine.length > 0 ? (
        <Queue
          heading="Your own proposed rates"
          rates={mine}
          actions={canManage ? ['withdraw'] : []}
          note="You may approve other people's rates but never your own — that is the four-eyes rule, not a missing permission. Withdraw one if it was wrong."
          callApprovers
          names={names}
          onDecided={onDecided}
        />
      ) : null}
    </div>
  );
}

/** One queue, decided as a batch: the API takes every id in one transaction. */
function Queue({
  heading,
  rates,
  actions,
  note,
  callApprovers = false,
  names,
  onDecided,
}: {
  heading: string;
  rates: TransportRate[];
  actions: Decision[];
  note?: string;
  /** Show who to call to get these approved: for the proposer's own, which they cannot approve. */
  callApprovers?: boolean;
  names: BoardNames;
  onDecided: () => void;
}) {
  const [asking, setAsking] = useState<Decision | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  /** Unticked rather than ticked, so everything waiting starts chosen. */
  const [unticked, setUnticked] = useState<Set<string>>(new Set());

  const chosen = rates.filter((r) => !unticked.has(r.id));
  const allChosen = chosen.length === rates.length;

  const decide = async (decision: Decision, reason: string) => {
    if (decision === 'reject' && reason.trim() === '') {
      setFailure('Say why they are being rejected, so the proposer knows what to change.');
      return;
    }
    setBusy(true);
    setFailure('');
    try {
      await api.post<{ items: TransportRate[] }>(`/transport-rates/${decision}`, {
        ids: chosen.map((r) => r.id),
        ...(reason.trim() ? { reason: reason.trim() } : {}),
      });
      setAsking(null);
      setUnticked(new Set());
      onDecided();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card heading={heading}>
      {note ? <p className="mb-3 text-sm text-muted">{note}</p> : null}
      {callApprovers ? (
        <p className="mb-3">
          <PricingApprovers />
        </p>
      ) : null}

      <Table caption={heading}>
        <thead>
          <tr>
            {actions.length > 0 ? (
              <th scope="col" className={TH}>
                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    className="size-4 accent-brand"
                    checked={allChosen}
                    onChange={() =>
                      setUnticked(allChosen ? new Set(rates.map((r) => r.id)) : new Set())
                    }
                  />
                  <span className="sr-only">
                    {allChosen ? 'Clear the whole list' : 'Choose the whole list'}
                  </span>
                </label>
              </th>
            ) : null}
            <th scope="col" className={TH}>
              Site
            </th>
            <th scope="col" className={TH}>
              Journey
            </th>
            <th scope="col" className={TH}>
              Covers
            </th>
            <th scope="col" className={TH}>
              Rate
            </th>
          </tr>
        </thead>
        <tbody>
          {rates.map((r) => (
            <tr key={r.id}>
              {actions.length > 0 ? (
                <td className={TD}>
                  <label className="flex cursor-pointer items-center gap-2">
                    <input
                      type="checkbox"
                      className="size-4 accent-brand"
                      checked={!unticked.has(r.id)}
                      onChange={() =>
                        setUnticked((previous) => {
                          const next = new Set(previous);
                          if (next.has(r.id)) next.delete(r.id);
                          else next.add(r.id);
                          return next;
                        })
                      }
                    />
                    <span className="sr-only">
                      {`${labelFor(COFFEE_FORMS, r.coffee_form)} at ${names.siteName(
                        r.facility_id,
                        r.facility_code,
                      )}`}
                    </span>
                  </label>
                </td>
              ) : null}
              <th scope="row" className={`${TD} font-semibold text-ink`}>
                {names.siteName(r.facility_id, r.facility_code)}
              </th>
              <td className={`${TD} text-xs`}>
                {labelFor(TRANSPORT_LEGS, r.leg)}
                <span className="block text-muted">{labelFor(COFFEE_FORMS, r.coffee_form)}</span>
              </td>
              <td className={`${TD} text-xs text-muted`}>{rateScope(r)}</td>
              <td className={TD}>
                <span className="font-semibold text-ink">{describeRate(r)}</span>
                <span className="block text-xs text-muted">v{r.version}</span>
                {r.notes ? <span className="block text-xs text-muted">{r.notes}</span> : null}
              </td>
            </tr>
          ))}
        </tbody>
      </Table>

      {actions.length > 0 && !asking ? (
        <div className="mt-4 flex flex-wrap items-center gap-3">
          {actions.includes('approve') ? (
            <Button disabled={chosen.length === 0} onPress={() => setAsking('approve')}>
              {`Approve ${chosen.length}`}
            </Button>
          ) : null}
          {actions.includes('reject') ? (
            <Button
              variant="ghost"
              disabled={chosen.length === 0}
              onPress={() => setAsking('reject')}
            >
              {`Reject ${chosen.length}`}
            </Button>
          ) : null}
          {actions.includes('withdraw') ? (
            <Button
              variant="ghost"
              disabled={chosen.length === 0}
              onPress={() => setAsking('withdraw')}
            >
              {`Withdraw ${chosen.length}`}
            </Button>
          ) : null}
          {chosen.length === 0 ? (
            <span className="text-sm text-muted">Tick a rate to decide on it.</span>
          ) : null}
        </div>
      ) : null}

      {asking ? (
        <div className="mt-4">
          <Confirm
            title={
              asking === 'approve'
                ? `Approve ${chosen.length} transport ${chosen.length === 1 ? 'rate' : 'rates'}?`
                : asking === 'reject'
                  ? `Reject ${chosen.length} transport ${chosen.length === 1 ? 'rate' : 'rates'}?`
                  : `Withdraw ${chosen.length} transport ${chosen.length === 1 ? 'rate' : 'rates'}?`
            }
            detail={
              asking === 'approve'
                ? 'They become the rates a transporter is paid by, from the moment each is in force. Fees already worked out keep the rate they used.'
                : asking === 'reject'
                  ? 'They will not take effect, and the proposer sees your reason.'
                  : 'They will not take effect. You can propose corrected rates afterwards.'
            }
            confirmLabel={
              asking === 'approve'
                ? `Approve ${chosen.length}`
                : asking === 'reject'
                  ? `Reject ${chosen.length}`
                  : `Withdraw ${chosen.length}`
            }
            danger={asking !== 'approve'}
            reasonLabel={asking === 'reject' ? 'Why are they rejected?' : 'Why (optional)'}
            busy={busy}
            onConfirm={(reason) => void decide(asking, reason)}
            onCancel={() => setAsking(null)}
          />
        </div>
      ) : null}

      {failure ? (
        <div className="mt-4">
          <Banner kind="danger">{failure}</Banner>
        </div>
      ) : null}
    </Card>
  );
}
