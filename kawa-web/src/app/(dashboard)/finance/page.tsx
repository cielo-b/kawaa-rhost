'use client';

import type { ReactNode } from 'react';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { deskSummary } from '@/lib/accountant';
import { api } from '@/lib/api';
import type { AgentMoney, AgentSettlement } from '@/lib/models';
import { formatAmount } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSeasonChoice } from '@/lib/use-season';

export default function AccountantDeskPage() {
  return (
    <Guard permissions={['payment.create', 'payment.execute', 'cash.reimburse.approve']}>
      <AccountantDesk />
    </Guard>
  );
}

function Stat({
  label,
  value,
  hint,
  href,
  action,
}: {
  label: string;
  value: ReactNode;
  hint: string;
  href: string;
  action: string;
}) {
  return (
    <Card>
      <p className="text-sm font-semibold text-muted">{label}</p>
      <p className="mt-1 text-2xl font-bold text-ink">{value}</p>
      <p className="mb-3 text-sm text-muted">{hint}</p>
      <LinkButton href={href} variant="secondary" size="sm">
        {action}
      </LinkButton>
    </Card>
  );
}

/**
 * The accountant's desk: one season's money at a glance, and where to go next.
 *
 * Nothing is computed here that the API does not already say. The figures are
 * the agent cash positions and statements added up, and each links to the
 * screen where the work is done.
 */
function AccountantDesk() {
  const session = useSession();
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;

  const desk = useResource<{ positions: AgentMoney[]; statements: AgentSettlement[] }>(
    async () => {
      if (!seasonId) return { positions: [], statements: [] };
      const [positions, statements] = await Promise.all([
        api.items<AgentMoney>('/agent-cash', { session_id: seasonId }),
        api.all<AgentSettlement>('/agent-settlements', { session_id: seasonId }),
      ]);
      return { positions, statements };
    },
    { positions: [], statements: [] },
    [seasonId],
  );

  const currency = desk.value.positions[0]?.currency ?? desk.value.statements[0]?.currency ?? 'RWF';
  const sum = deskSummary(desk.value.positions, desk.value.statements);
  const money = (cents: number) => formatAmount(cents, currency);
  const canApprove = session.can('cash.reimburse.approve');
  const canPay = session.can('payment.execute');

  return (
    <>
      <PageHeader
        title="Accountant desk"
        subtitle="What the cooperative holds, owes and has yet to pay out this season."
      />

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty title="No season" hint="Money belongs to a buying season.">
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

          {desk.error ? (
            <Banner kind="danger">{errorMessage(desk.error)}</Banner>
          ) : desk.isLoading ? (
            <Loading label="Adding up the season…" />
          ) : (
            <>
              {sum.awaitingApproval > 0 && canApprove ? (
                <Banner kind="warn">
                  {sum.awaitingApproval === 1
                    ? 'One statement is waiting for your approval.'
                    : `${sum.awaitingApproval} statements are waiting for your approval.`}
                </Banner>
              ) : null}
              {sum.awaitingPayment.count > 0 && canPay ? (
                <Banner kind="info">
                  {sum.awaitingPayment.count === 1
                    ? `One approved statement, ${money(sum.awaitingPayment.cents)}, is ready to pay.`
                    : `${sum.awaitingPayment.count} approved statements, ${money(sum.awaitingPayment.cents)}, are ready to pay.`}
                </Banner>
              ) : null}

              <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <Stat
                  label="Cash held by agents"
                  value={money(sum.floatInHand)}
                  hint={`${sum.agentsHoldingFloat} ${sum.agentsHoldingFloat === 1 ? 'agent holds' : 'agents hold'} cooperative cash.`}
                  href="/finance/agent-cash"
                  action="Agent money"
                />
                <Stat
                  label="Owed to agents"
                  value={money(sum.owedUnclaimed)}
                  hint={`${sum.agentsToSettle} ${sum.agentsToSettle === 1 ? 'agent' : 'agents'} with no statement yet.`}
                  href="/finance/agent-cash"
                  action="Draw up statements"
                />
                <Stat
                  label="Statements to approve"
                  value={sum.awaitingApproval}
                  hint="Drawn up and waiting for a second pair of eyes."
                  href="/finance/agent-settlements"
                  action="Agent statements"
                />
                <Stat
                  label="Ready to pay"
                  value={money(sum.awaitingPayment.cents)}
                  hint={`${sum.awaitingPayment.count} approved ${sum.awaitingPayment.count === 1 ? 'statement' : 'statements'}.`}
                  href="/finance/agent-settlements"
                  action="Pay out"
                />
              </div>
            </>
          )}
        </div>
      )}
    </>
  );
}
