'use client';

import { Banner, Empty, Loading } from '@/components/ui/layout';
import { api } from '@/lib/api';
import type { OversightReport } from '@/lib/models';
import { fileName } from '@/lib/csv';
import { warningText } from '@/lib/oversight';
import { reportRows } from '@/lib/oversight-export';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

import { ExportButtons } from './export-buttons';
import { Buyers, Finance, FarmerPayments, Workers } from './report-money';
import { Coffee, Members, Structure } from './report-operations';
import { Section } from './section';

/**
 * What a regulator needs to know about one cooperative: what to look into first, then the figures.
 * A card comes back null, and is left out, unless the regulator was granted that data and the person
 * holds the permission for the card.
 */
export function CooperativeReport({
  coopId,
  query,
  cooperative,
  season,
}: {
  coopId: string;
  query: { season_id?: string };
  /** The cooperative's and the season's names, to head what is printed or downloaded. */
  cooperative: string;
  season: string;
}) {
  const report = useResource<OversightReport | null>(
    () => api.get<OversightReport>(`/oversight/cooperatives/${coopId}/report`, query),
    null,
    [coopId, query.season_id ?? ''],
  );
  if (report.isLoading) return <Loading />;
  if (report.error) return <Banner kind="danger">{errorMessage(report.error)}</Banner>;
  const r = report.value;
  if (!r) return null;
  const { currency } = r;
  const cards = [r.farmer_payments, r.workers, r.coffee, r.finance, r.buyers, r.members];
  if (cards.every((card) => !card) && !r.structure) {
    return (
      <Empty
        title="No report cards to show"
        hint="Your administrator gives permission for each card, within what was granted to your organization."
      />
    );
  }
  return (
    <div className="flex flex-col gap-8">
      <div className="hidden print:block">
        <h2 className="text-xl font-extrabold text-ink">{cooperative}</h2>
        <p className="text-sm text-muted">
          {season} · made on {new Date(r.generated_at).toLocaleString()}
        </p>
      </div>
      <ExportButtons
        name={fileName(cooperative, season)}
        rows={() => reportRows(r, [cooperative, season])}
      />
      <p className="text-sm text-muted">
        Bought, paid, sold, income and costs follow the season chosen. Money still owed, balances,
        stock, members and sites are as they stand today.
      </p>
      <Warnings report={r} />
      {r.farmer_payments ? <FarmerPayments pay={r.farmer_payments} currency={currency} /> : null}
      {r.workers ? <Workers pay={r.workers} currency={currency} /> : null}
      {r.coffee ? (
        <Coffee rows={r.coffee} deliveries={r.deliveries ?? 0} currency={currency} />
      ) : null}
      {r.finance ? <Finance books={r.finance} currency={currency} /> : null}
      {r.buyers ? <Buyers book={r.buyers} currency={currency} /> : null}
      {r.members ? <Members members={r.members} /> : null}
      {r.structure ? <Structure structure={r.structure} /> : null}
    </div>
  );
}

function Warnings({ report }: { report: OversightReport }) {
  return (
    <Section title="To look into">
      {report.warnings.length === 0 ? (
        <Empty title="Nothing found" hint="Only the cards you may view are checked." />
      ) : (
        <ul className="flex flex-col gap-2">
          {report.warnings.map((w) => (
            <li
              key={w.kind}
              className="rounded-field bg-warn-soft px-4 py-3 text-sm font-medium text-warn"
            >
              {warningText(w, report.currency)}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}
