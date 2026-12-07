import { LinkButton } from '@/components/ui/button';
import { Empty, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import type { StockOutRequest } from '@/lib/models';
import { formLabel, kilos, money } from '@/lib/oversight';
import { REQUEST_STATUS_LABELS } from '@/lib/stock';

const TONE = { pending: 'warn', approved: 'ok', rejected: 'danger' } as const;

/** The mill's sales, newest first. Approving and pricing them is done where every sale is. */
export function Sales({ sales, facilityId }: { sales: StockOutRequest[]; facilityId: string }) {
  if (sales.length === 0) {
    return (
      <Empty
        title="No sale yet"
        hint="Record a sale. It leaves the stock once somebody with the stock approver role approves it."
      />
    );
  }
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted">
          A sale is approved by the stock approver and priced by the sales manager.
        </p>
        <LinkButton href={`/stock?site=${facilityId}`} variant="secondary" size="sm">
          Approve or set prices
        </LinkButton>
      </div>
      <Table caption="Sales of the dry mill">
        <thead>
          <tr>
            {['Asked', 'Buyer', 'Coffee', 'Total', 'Value', 'Status'].map((h) => (
              <th key={h} scope="col" className={TH}>
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {sales.map((s) => (
            <tr key={s.id}>
              <th scope="row" className={`${TD} font-normal`}>
                <span className="block font-medium text-ink">
                  {new Date(s.requested_at).toLocaleDateString()}
                </span>
                <span className="block text-xs text-muted">{s.requested_by ?? '—'}</span>
              </th>
              <td className={TD}>
                {s.counterparty ?? '—'}
                {s.reference ? (
                  <span className="block text-xs text-muted">{s.reference}</span>
                ) : null}
              </td>
              <td className={`${TD} text-xs`}>
                {s.lines.map((l, i) => (
                  <span key={i} className="block">
                    {l.grade_name ?? 'Not by grade'} · {formLabel(l.coffee_form).toLowerCase()}:{' '}
                    {kilos(l.kg)}
                  </span>
                ))}
              </td>
              <td className={TD}>{kilos(s.total_kg)}</td>
              <td className={TD}>
                {s.amount ? (
                  money(s.amount, s.currency ?? '')
                ) : (
                  <span className="text-muted">—</span>
                )}
              </td>
              <td className={TD}>
                <Tag kind={TONE[s.status]}>{REQUEST_STATUS_LABELS[s.status]}</Tag>
                {s.decision_reason ? (
                  <span className="mt-1 block text-xs text-muted">{s.decision_reason}</span>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}
