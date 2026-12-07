'use client';

import Link from 'next/link';

import { Guard } from '@/components/guards';
import { ExportButtons } from '@/components/oversight/export-buttons';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { fileName } from '@/lib/csv';
import { dateInput } from '@/lib/datetime';
import type { OversightSummaryRow } from '@/lib/models';
import { kilos, money, warningText } from '@/lib/oversight';
import { summaryRows } from '@/lib/oversight-export';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

export default function OverviewPage() {
  const session = useSession();
  if (!session.isRegulator) {
    return <Banner kind="warn">This page is for regulators.</Banner>;
  }
  return (
    <Guard permissions={['oversight.view']}>
      <Overview />
    </Guard>
  );
}

const FIGURES = [
  'Coffee bought',
  'Owed to farmers',
  'Owed to workers',
  'Overdue from buyers',
  'Loans',
  'Farmers',
];

/** Every cooperative overseen on one page, those with the most to look into first. */
function Overview() {
  const summary = useResource(
    () => api.items<OversightSummaryRow>('/oversight/summary'),
    [] as OversightSummaryRow[],
    [],
  );
  const rows = summary.value;

  return (
    <>
      <PageHeader
        title="Overview"
        subtitle="Every cooperative you oversee, those with the most to look into first. Coffee bought is for each one’s latest season; money owed and loans are as they stand today."
      >
        {rows.length > 0 ? (
          <ExportButtons
            name={fileName('cooperatives', dateInput(new Date()))}
            rows={() => summaryRows(rows)}
          />
        ) : null}
      </PageHeader>

      {summary.isLoading ? (
        <Loading label="Adding up each cooperative…" />
      ) : summary.error ? (
        <Banner kind="danger">{errorMessage(summary.error)}</Banner>
      ) : rows.length === 0 ? (
        <Empty
          title="No cooperatives yet"
          hint="An administrator grants a regulator access to each cooperative when registering it."
        />
      ) : (
        <Table caption="Cooperatives overseen">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Cooperative
              </th>
              <th scope="col" className={TH}>
                To look into
              </th>
              {FIGURES.map((h) => (
                <th key={h} scope="col" className={`${TH} text-right`}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.cooperative_id}>
                <th scope="row" className={`${TD} font-medium`}>
                  <Link href={`/oversight?coop=${r.cooperative_id}`}>{r.name}</Link>
                  <span className="block text-xs font-normal text-muted">
                    {[r.district, r.season_name].filter(Boolean).join(' · ')}
                  </span>
                </th>
                <td className={TD}>
                  {r.warnings.length === 0 ? (
                    <Tag kind="ok">Nothing found</Tag>
                  ) : (
                    <details>
                      <summary className="cursor-pointer">
                        <Tag kind="warn">
                          {r.warnings.length} {r.warnings.length === 1 ? 'warning' : 'warnings'}
                        </Tag>
                      </summary>
                      <ul className="mt-2 flex max-w-sm flex-col gap-1 text-xs">
                        {r.warnings.map((w) => (
                          <li key={w.kind}>{warningText(w, r.currency)}</li>
                        ))}
                      </ul>
                    </details>
                  )}
                </td>
                {[
                  r.bought_kg === null ? null : kilos(r.bought_kg),
                  ...[r.farmers_owed, r.workers_owed, r.buyers_overdue, r.loans].map((v) =>
                    v === null ? null : money(v, r.currency),
                  ),
                  r.farmers === null ? null : r.farmers.toLocaleString('en-US'),
                ].map((v, i) => (
                  <td key={i} className={`${TD} text-right`}>
                    {v ?? <span className="text-muted">Not shown</span>}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </>
  );
}
