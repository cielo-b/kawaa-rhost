'use client';

import { useState } from 'react';

import { PricingApprovers } from '@/components/call-approvers';
import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { COFFEE_FORMS, PAYMENT_TERMS, labelFor, type Price } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { approvalsLine, splitPending } from '@/lib/pricing';
import { ApiError, errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSeasonChoice, withSeason } from '@/lib/use-season';
import { useBoardNames, type BoardNames } from '@/lib/use-names';

/** Anyone who may see prices may see what is proposed; deciding needs more. */
export default function PriceApprovalsPage() {
  return (
    <Guard permissions={['pricing.view']}>
      <PriceApprovals />
    </Guard>
  );
}

/** What a confirmation is about. */
type Decision = 'approve' | 'reject' | 'withdraw';

/**
 * The prices waiting to be approved.
 *
 * Four-eyes: the API refuses an approval by the person who proposed it, so this
 * screen splits the queue — other people's proposals to decide on, and your own
 * to withdraw if you got one wrong. Nothing on this page is in force; until a
 * proposal is approved the old price is still what the field applies.
 *
 * A proposal below the regulator's floor price cannot be approved by accident:
 * the API answers 409 `confirm_below_reference_required` and the approval has
 * to be repeated deliberately, which is what the second confirmation here is.
 */
function PriceApprovals() {
  const user = useSession();
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;

  const prices = useResource<Price[]>(
    () =>
      seasonId
        ? api.items<Price>(`/sessions/${seasonId}/prices`, { status: 'pending_approval' })
        : Promise.resolve([]),
    [],
    [seasonId],
  );

  const canApprove = user.canOrgWide('pricing.approve');
  const canPropose = user.can('pricing.create');
  /**
   * Whether this organization still wants two people. Your own proposals can
   * never be self-approved, so without this the screen just shows no button
   * and leaves the reason to be guessed.
   */
  const required = user.activeOrganization?.price_approvals_required ?? 1;
  const needsApproval = required > 0;
  const { toDecide, own } = splitPending(prices.value, user.user?.id ?? null);
  // A Price carries only codes, so the names come from the season's board —
  // the screen says "Gold at Rwinyana", not "G at RWINYANA".
  const names = useBoardNames(seasonId);

  return (
    <>
      <PageHeader
        title="Proposed prices"
        subtitle={`None of these is in force. ${approvalsLine(required)}`}
      >
        {seasonId ? (
          <LinkButton href={withSeason('/pricing', seasonId)} variant="ghost">
            Back to prices
          </LinkButton>
        ) : null}
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty title="No season" hint="Proposals belong to a buying season.">
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <SeasonPicker
              seasons={seasons.seasons}
              selectedId={seasonId}
              onSelect={seasons.select}
            />
          </Card>

          {prices.isLoading || names.isLoading ? (
            <Loading label="Loading proposals…" />
          ) : prices.error ? (
            <Banner kind="danger">{errorMessage(prices.error)}</Banner>
          ) : prices.value.length === 0 ? (
            <Empty
              title="Nothing waiting"
              hint="Every proposed price in this season has been decided. The board shows what is in force."
            >
              {canPropose ? (
                <LinkButton href={withSeason('/pricing/propose', seasonId)} variant="secondary">
                  Set prices
                </LinkButton>
              ) : null}
            </Empty>
          ) : (
            <>
              <Queue
                heading="Waiting for your decision"
                empty="Nothing here is someone else's proposal."
                prices={toDecide}
                actions={canApprove ? ['approve', 'reject'] : []}
                note={
                  canApprove
                    ? undefined
                    : 'Approving prices needs the pricing.approve permission, which you do not hold.'
                }
                names={names}
                onDecided={prices.reload}
              />
              <Queue
                heading="Your own proposals"
                empty="You have proposed nothing that is still waiting."
                prices={own}
                actions={canPropose ? ['withdraw'] : []}
                note={ownNote(needsApproval, canApprove)}
                callApprovers
                names={names}
                onDecided={prices.reload}
              />
            </>
          )}
        </div>
      )}
    </>
  );
}

/** One queue of proposals and what may be done to them. */
function Queue({
  heading,
  empty,
  prices,
  actions,
  note,
  callApprovers = false,
  names,
  onDecided,
}: {
  heading: string;
  empty: string;
  prices: Price[];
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
  /** Set once the API has asked for the below-floor approval to be repeated. */
  const [confirmBelow, setConfirmBelow] = useState(false);
  /**
   * The rows the user has *unticked*, rather than the ones they have ticked.
   *
   * Everything waiting is selected to begin with, because approving the batch
   * someone just proposed is the whole job — so the common case is one click,
   * and unticking is the exception. Holding the exceptions means a proposal
   * that arrives while the screen is open is included rather than silently
   * left out, and needs no effect to keep in step.
   */
  const [unticked, setUnticked] = useState<Set<string>>(new Set());

  const chosen = prices.filter((p) => !unticked.has(p.id));
  const allChosen = chosen.length === prices.length;

  const toggle = (id: string) =>
    setUnticked((previous) => {
      const next = new Set(previous);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const toggleAll = () => setUnticked(allChosen ? new Set(prices.map((p) => p.id)) : new Set());

  /**
   * Decides every chosen proposal in one request. The API applies the whole
   * batch or none of it, so a price list is never left half approved.
   */
  const decide = async (decision: Decision, reason: string, confirm: boolean) => {
    // The API requires a reason to reject and answers 422 without one.
    if (decision === 'reject' && reason.trim() === '') {
      setFailure('Say why they are being rejected, so the proposer knows what to change.');
      return;
    }
    setBusy(true);
    setFailure('');
    try {
      await api.post<{ items: Price[] }>(`/prices/${decision}`, {
        ids: chosen.map((p) => p.id),
        ...(reason.trim() ? { reason: reason.trim() } : {}),
        ...(confirm ? { confirm_below_reference: true } : {}),
      });
      setAsking(null);
      setConfirmBelow(false);
      setUnticked(new Set());
      onDecided();
    } catch (e) {
      // The one refusal that is a question rather than an error: something in
      // the batch is under the floor, so the API wants it repeated deliberately.
      if (e instanceof ApiError && e.code === 'confirm_below_reference_required') {
        setConfirmBelow(true);
        setFailure('');
      } else {
        setFailure(errorMessage(e));
      }
    } finally {
      setBusy(false);
    }
  };

  const start = (decision: Decision) => {
    setFailure('');
    setConfirmBelow(false);
    setAsking(decision);
  };

  /** How many of the chosen proposals are under the regulator's floor. */
  const belowCount = chosen.filter((p) => p.below_reference).length;

  return (
    <Card heading={heading}>
      {note ? <p className="mb-3 text-sm text-muted">{note}</p> : null}
      {callApprovers && prices.length > 0 ? (
        <p className="mb-3">
          <PricingApprovers />
        </p>
      ) : null}

      {prices.length === 0 ? (
        <p className="text-sm text-muted">{empty}</p>
      ) : (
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
                      onChange={toggleAll}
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
                Grade
              </th>
              <th scope="col" className={TH}>
                Terms
              </th>
              <th scope="col" className={TH}>
                Price / kg
              </th>
              <th scope="col" className={TH}>
                Version
              </th>
              <th scope="col" className={TH}>
                In force from
              </th>
            </tr>
          </thead>
          <tbody>
            {prices.map((p) => (
              <tr key={p.id}>
                {actions.length > 0 ? (
                  <td className={TD}>
                    <label className="flex cursor-pointer items-center gap-2">
                      <input
                        type="checkbox"
                        className="size-4 accent-brand"
                        checked={!unticked.has(p.id)}
                        onChange={() => toggle(p.id)}
                      />
                      <span className="sr-only">
                        {`${names.gradeName(p.grade_id, p.grade_code)} at ${names.siteName(
                          p.facility_id,
                          p.facility_code,
                        )}`}
                      </span>
                    </label>
                  </td>
                ) : null}
                <th scope="row" className={`${TD} font-semibold text-ink`}>
                  {names.siteName(p.facility_id, p.facility_code)}
                  <span className="block font-mono text-xs font-normal text-muted">
                    {p.facility_code}
                  </span>
                </th>
                <td className={TD}>
                  <span className="font-semibold text-ink">
                    {names.gradeName(p.grade_id, p.grade_code)}
                  </span>
                  <span className="block text-xs text-muted">
                    {p.grade_code} · {labelFor(COFFEE_FORMS, p.coffee_form)}
                  </span>
                </td>
                <td className={TD}>
                  {labelFor(PAYMENT_TERMS, p.payment_terms)}
                  {p.deferred_due_days === null ? null : (
                    <span className="block text-xs text-muted">{p.deferred_due_days} days</span>
                  )}
                </td>
                <td className={TD}>
                  <span className="font-semibold text-ink">
                    {formatPrice(p.price_per_kg, p.currency)}
                  </span>
                  {p.below_reference ? (
                    <span className="ml-2">
                      <Tag kind="warn">below floor</Tag>
                    </span>
                  ) : null}
                  {p.reference_price_per_kg ? (
                    <span className="block text-xs text-muted">
                      {`floor ${formatPrice(p.reference_price_per_kg, p.currency)}`}
                    </span>
                  ) : null}
                </td>
                <td className={TD}>
                  v{p.version}
                  {p.approvals > 0 ? (
                    <span className="block text-xs text-muted">{`${p.approvals} approved so far`}</span>
                  ) : null}
                </td>
                <td className={`${TD} text-xs text-muted`}>
                  {new Date(p.effective_from).toLocaleString()}
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}

      {/* One decision for the whole batch: the API applies up to 500 in a
          single transaction, so approving a price list is one action. */}
      {prices.length > 0 && actions.length > 0 && !asking ? (
        <div className="mt-4 flex flex-wrap items-center gap-3">
          {actions.includes('approve') ? (
            <Button disabled={chosen.length === 0} onPress={() => start('approve')}>
              {chosen.length === prices.length && prices.length > 1
                ? `Approve all ${prices.length}`
                : `Approve ${chosen.length}`}
            </Button>
          ) : null}
          {actions.includes('reject') ? (
            <Button variant="ghost" disabled={chosen.length === 0} onPress={() => start('reject')}>
              {`Reject ${chosen.length}`}
            </Button>
          ) : null}
          {actions.includes('withdraw') ? (
            <Button
              variant="ghost"
              disabled={chosen.length === 0}
              onPress={() => start('withdraw')}
            >
              {`Withdraw ${chosen.length}`}
            </Button>
          ) : null}
          {chosen.length === 0 ? (
            <span className="text-sm text-muted">Tick a price to decide on it.</span>
          ) : belowCount > 0 ? (
            <span className="text-sm font-medium text-warn">
              {`${belowCount} of these ${belowCount === 1 ? 'is' : 'are'} below the regulator's floor price.`}
            </span>
          ) : null}
        </div>
      ) : null}

      {prices.some((p) => p.notes) ? (
        <dl className="mt-4 flex flex-col gap-2 text-sm">
          {prices
            .filter((p) => p.notes)
            .map((p) => (
              <div key={p.id} className="flex gap-2">
                <dt className="font-semibold text-ink">
                  {names.gradeName(p.grade_id, p.grade_code)} at{' '}
                  {names.siteName(p.facility_id, p.facility_code)}
                </dt>
                <dd className="text-muted">{p.notes}</dd>
              </div>
            ))}
        </dl>
      ) : null}

      {asking ? (
        <div className="mt-4">
          <Confirm
            title={titleFor(asking, chosen.length, confirmBelow)}
            detail={`${describe(chosen, names)} ${detailFor(asking, confirmBelow, belowCount)}`}
            confirmLabel={
              confirmBelow
                ? `Approve ${chosen.length} below the floor price`
                : asking === 'approve'
                  ? `Approve ${chosen.length}`
                  : asking === 'reject'
                    ? `Reject ${chosen.length}`
                    : `Withdraw ${chosen.length}`
            }
            danger={asking !== 'approve' || confirmBelow}
            reasonLabel={asking === 'reject' ? 'Why are they rejected?' : 'Why (optional)'}
            busy={busy}
            onConfirm={(reason) => void decide(asking, reason, confirmBelow)}
            onCancel={() => {
              setAsking(null);
              setConfirmBelow(false);
            }}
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

/**
 * Why there is no approve button on your own proposals, and what to do instead.
 *
 * Four-eyes is not a permission problem, so "you lack pricing.approve" would be
 * wrong and confusing for the administrator who holds everything. The honest
 * answer depends on whether the organization still wants two people.
 */
function ownNote(needsApproval: boolean, canApprove: boolean): string {
  if (!canApprove) {
    return 'Approving prices needs the pricing.approve permission, which you do not hold. Withdraw a proposal if it was wrong.';
  }
  if (needsApproval) {
    return (
      'You may approve other people’s prices but never your own — that is the four-eyes rule, ' +
      'not a missing permission. Where one person runs the cooperative, the cooperative’s ' +
      'administrator can set it to no approvals under Who approves; prices you set then take effect as ' +
      'soon as you save them. Anything already waiting here has to be withdrawn and set again.'
    );
  }
  return (
    'This organization no longer needs a second approver, so prices you set now take effect on ' +
    'save. These were proposed while it did, so they still cannot be self-approved: withdraw them ' +
    'and set them again, and they will apply at once.'
  );
}

/** The batch in words, so a confirmation says what it is about to change. */
function describe(chosen: Price[], names: BoardNames): string {
  const named = (p: Price) =>
    `${names.gradeName(p.grade_id, p.grade_code)} at ${names.siteName(p.facility_id, p.facility_code)}`;
  if (chosen.length === 0) return '';
  if (chosen.length === 1) return `${named(chosen[0]!)}.`;
  const shown = chosen.slice(0, 3).map(named);
  const rest = chosen.length - shown.length;
  return rest > 0 ? `${shown.join(', ')} and ${rest} more.` : `${shown.join(', ')}.`;
}

function titleFor(decision: Decision, count: number, confirmBelow: boolean): string {
  const many = count === 1 ? 'this price' : `these ${count} prices`;
  if (confirmBelow) return `Some are below the floor. Approve ${many} anyway?`;
  if (decision === 'approve') return `Approve ${many}?`;
  if (decision === 'reject') return `Reject ${many}?`;
  return `Withdraw ${many}?`;
}

function detailFor(decision: Decision, confirmBelow: boolean, belowCount: number): string {
  if (confirmBelow) {
    return `${belowCount === 1 ? 'One is' : `${belowCount} are`} under the regulator's floor price. The regulator sets that floor, so approving them is a deliberate decision and is recorded against your name.`;
  }
  if (decision === 'approve') {
    return 'They become the prices the field applies, from the moment each is in force. Deliveries already recorded keep the price they were taken at.';
  }
  if (decision === 'reject') {
    return 'They will not take effect, and the proposer sees your reason.';
  }
  return 'They will not take effect. You can propose corrected prices afterwards.';
}
