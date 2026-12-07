'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { approvalSummary, expenseSummary, stockSummary, weightSummary } from '@/lib/limits';
import type { ApprovalRules, ExpenseSettings, StockTolerance, WeightTolerance } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function LimitsPage() {
  return (
    <Guard
      orgWide
      permissions={[
        'weight.tolerance.manage',
        'stock.tolerance.manage',
        'expense.manage',
        'approval.manage',
      ]}
    >
      <Limits />
    </Guard>
  );
}

/** One limit: what it is for, where it stands now, and the page that changes it. */
function LimitCard({
  title,
  purpose,
  summary,
  error,
  href,
}: {
  title: string;
  purpose: string;
  summary: string | null;
  error: unknown;
  href: string;
}) {
  return (
    <Card heading={title}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted">{purpose}</p>
        {error ? (
          <Banner kind="danger">{errorMessage(error)}</Banner>
        ) : summary === null ? (
          <Loading label="Reading the limit…" />
        ) : (
          <p className="text-base font-semibold text-ink">{summary}</p>
        )}
        <div>
          <LinkButton href={href} variant="secondary">
            Change
            <span className="sr-only"> {title}</span>
          </LinkButton>
        </div>
      </div>
    </Card>
  );
}

/**
 * The limits a Director sets, on one page that shows where each stands. Each is changed on its own
 * page, and only the ones this user may change are shown, so nobody is offered a button the API
 * would refuse.
 */
function Limits() {
  const user = useSession();
  const canWeight = user.can('weight.tolerance.manage');
  const canStock = user.can('stock.tolerance.manage');
  const canExpense = user.can('expense.manage');
  const canApproval = user.can('approval.manage');

  const weight = useResource<WeightTolerance | null>(
    () => (canWeight ? api.get<WeightTolerance>('/weight-tolerance') : Promise.resolve(null)),
    null,
    [canWeight],
  );
  const stock = useResource<StockTolerance | null>(
    () => (canStock ? api.get<StockTolerance>('/stock/tolerance') : Promise.resolve(null)),
    null,
    [canStock],
  );
  const expense = useResource<ExpenseSettings | null>(
    () => (canExpense ? api.get<ExpenseSettings>('/expense-settings') : Promise.resolve(null)),
    null,
    [canExpense],
  );

  const approvals = useResource<ApprovalRules | null>(
    () => (canApproval ? api.get<ApprovalRules>('/approval-rules') : Promise.resolve(null)),
    null,
    [canApproval],
  );

  return (
    <>
      <PageHeader
        title="Limits & approvals"
        subtitle="How far things may differ, and how much may be spent, before somebody else has to decide."
      />
      <div className="grid max-w-5xl gap-5 lg:grid-cols-2">
        {canWeight ? (
          <LimitCard
            title="Weight limit"
            purpose="How much two weighings of the same coffee may differ before it is flagged for a manager."
            summary={weight.value ? weightSummary(weight.value) : null}
            error={weight.error}
            href="/weight-limit"
          />
        ) : null}
        {canStock ? (
          <LimitCard
            title="Stock limit"
            purpose="How far a stock count may differ from the books before somebody else must approve it."
            summary={stock.value ? stockSummary(stock.value) : null}
            error={stock.error}
            href="/stock-limit"
          />
        ) : null}
        {canExpense ? (
          <LimitCard
            title="Expenses and cash out"
            purpose="The amount up to which an expense or a cash payment needs no approval, and the kinds of expense."
            summary={expense.value ? expenseSummary(expense.value) : null}
            error={expense.error}
            href="/expense-settings"
          />
        ) : null}
        {canApproval ? (
          <LimitCard
            title="Who approves"
            purpose="How many people must approve a payment before it goes ahead, and who they may be, depending on the amount."
            summary={approvals.value ? approvalSummary(approvals.value) : null}
            error={approvals.error}
            href="/approval-rules"
          />
        ) : null}
      </div>
    </>
  );
}
