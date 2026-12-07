'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  APPROVAL_STATUSES,
  COFFEE_FORMS,
  PAYMENT_TERMS,
  labelFor,
  type ApprovalStatus,
  type Price,
} from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { approvalTone, groupHistory } from '@/lib/pricing';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSeasonChoice, withSeason } from '@/lib/use-season';
import { useBoardNames } from '@/lib/use-names';

export default function PriceHistoryPage() {
  return (
    <Guard permissions={['pricing.view']}>
      <PriceHistory />
    </Guard>
  );
}

/** The statuses worth filtering by, plus everything. */
const FILTERS: { value: ApprovalStatus | ''; label: string }[] = [
  { value: '', label: 'Every version' },
  ...APPROVAL_STATUSES.map((s) => ({ value: s.value as ApprovalStatus | '', label: s.label })),
];

/**
 * Every price this season has ever had, grouped by site and grade.
 *
 * This is the audit trail, and it is why the API versions prices instead of
 * overwriting them: a delivery keeps the version it was priced at, so the row
 * that was in force last March still has to be readable this July. If a farmer
 * disputes what they were paid, the answer is here.
 */
function PriceHistory() {
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;
  const currency = seasons.selected?.currency ?? '';

  const [status, setStatus] = useState<ApprovalStatus | ''>('');

  const prices = useResource<Price[]>(
    () =>
      seasonId
        ? api.items<Price>(`/sessions/${seasonId}/prices`, status ? { status } : undefined)
        : Promise.resolve([]),
    [],
    [seasonId, status],
  );

  const series = groupHistory(prices.value);
  // A Price carries only codes, so the names come from the season's board:
  // each group is headed by the real names, "Gold at Rwinyana".
  const names = useBoardNames(seasonId);

  return (
    <>
      <PageHeader
        title="Price history"
        subtitle="Every version of every price in this season. A delivery keeps the price it was taken at, so nothing here is ever overwritten."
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
        <Empty title="No season" hint="Prices belong to a buying season.">
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <div className="flex flex-wrap items-center gap-4">
              <SeasonPicker
                seasons={seasons.seasons}
                selectedId={seasonId}
                onSelect={seasons.select}
              />
              <label className="flex items-center gap-2 text-sm">
                <span className="font-semibold text-ink">Show</span>
                <select
                  value={status}
                  onChange={(e) => setStatus(e.target.value as ApprovalStatus | '')}
                  className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
                >
                  {FILTERS.map((f) => (
                    <option key={f.value} value={f.value}>
                      {f.label}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          </Card>

          {prices.isLoading || names.isLoading ? (
            <Loading label="Loading prices…" />
          ) : prices.error ? (
            <Banner kind="danger">{errorMessage(prices.error)}</Banner>
          ) : series.length === 0 ? (
            <Empty
              title="No price recorded"
              hint={
                status
                  ? 'No price in this season has that status. Try showing every version.'
                  : 'No price has been proposed in this season yet.'
              }
            />
          ) : (
            series.map((s) => (
              <Card
                key={`${s.facilityId}-${s.gradeId}-${s.terms}`}
                heading={`${names.gradeName(s.gradeId, s.gradeCode)} at ${names.siteName(
                  s.facilityId,
                  s.facilityCode,
                )} · ${labelFor(PAYMENT_TERMS, s.terms)}`}
                padded={false}
              >
                <Table
                  caption={`Price versions for ${names.gradeName(
                    s.gradeId,
                    s.gradeCode,
                  )} at ${names.siteName(s.facilityId, s.facilityCode)}`}
                >
                  <thead>
                    <tr>
                      <th scope="col" className={TH}>
                        Version
                      </th>
                      <th scope="col" className={TH}>
                        Price / kg
                      </th>
                      <th scope="col" className={TH}>
                        Status
                      </th>
                      <th scope="col" className={TH}>
                        In force from
                      </th>
                      <th scope="col" className={TH}>
                        Proposed
                      </th>
                      <th scope="col" className={TH}>
                        Decided
                      </th>
                      <th scope="col" className={TH}>
                        Why
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {s.versions.map((p) => (
                      <tr key={p.id}>
                        <th scope="row" className={`${TD} font-semibold text-ink`}>
                          v{p.version}
                        </th>
                        <td className={TD}>
                          <span className="font-semibold text-ink">
                            {formatPrice(p.price_per_kg, currency || p.currency)}
                          </span>
                          {p.below_reference ? (
                            <span className="ml-2">
                              <Tag kind="warn">below floor</Tag>
                            </span>
                          ) : null}
                          {p.deferred_due_days === null ? null : (
                            <span className="block text-xs text-muted">
                              paid within {p.deferred_due_days} days
                            </span>
                          )}
                        </td>
                        <td className={TD}>
                          <Tag kind={approvalTone(p.status)}>
                            {labelFor(APPROVAL_STATUSES, p.status)}
                          </Tag>
                        </td>
                        <td className={`${TD} text-xs text-muted`}>
                          {new Date(p.effective_from).toLocaleString()}
                        </td>
                        <td className={`${TD} text-xs text-muted`}>
                          {new Date(p.created_at).toLocaleString()}
                        </td>
                        <td className={`${TD} text-xs text-muted`}>
                          {p.decided_at ? new Date(p.decided_at).toLocaleString() : '—'}
                        </td>
                        <td className={`${TD} text-muted`}>
                          {p.decision_reason ?? p.notes ?? '—'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </Table>
                <p className="px-4 py-3 text-xs text-muted">
                  {labelFor(COFFEE_FORMS, s.versions[0]?.coffee_form ?? 'cherry')}
                </p>
              </Card>
            ))
          )}
        </div>
      )}
    </>
  );
}
