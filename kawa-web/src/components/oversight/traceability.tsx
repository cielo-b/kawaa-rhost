'use client';

import { Banner, Empty, Loading } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { fileName } from '@/lib/csv';
import type { OversightTraceability } from '@/lib/models';
import { formLabel, kilos } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { flowSteps, statusLabel, traceRows, type Step } from '@/lib/traceability';

import { ExportButtons } from './export-buttons';
import { Section } from './section';
import { Stat } from './stat';

const GRID = 'grid gap-3 sm:grid-cols-2 lg:grid-cols-4';
const day = (iso: string) => new Date(iso).toLocaleDateString();

/** Where one cooperative's coffee went, and which records of it were changed. */
export function Traceability({
  coopId,
  query,
  cooperative,
  season,
}: {
  coopId: string;
  query: { season_id?: string };
  cooperative: string;
  season: string;
}) {
  const data = useResource<OversightTraceability | null>(
    () => api.get<OversightTraceability>(`/oversight/cooperatives/${coopId}/traceability`, query),
    null,
    [coopId, query.season_id ?? ''],
  );
  if (data.isLoading) return <Loading />;
  if (data.error) return <Banner kind="danger">{errorMessage(data.error)}</Banner>;
  const t = data.value;
  if (!t) return null;
  const { cherry, parchment } = flowSteps(t.flow);
  const c = t.changes;
  return (
    <div className="flex flex-col gap-8">
      <div className="hidden print:block">
        <h2 className="text-xl font-extrabold text-ink">{cooperative}</h2>
        <p className="text-sm text-muted">Traceability · {season}</p>
      </div>
      <ExportButtons
        name={fileName(cooperative, season, 'traceability')}
        rows={() => traceRows(t, [cooperative, season])}
      />
      <p className="text-sm text-muted">
        Weights follow the season chosen; stock is as it stands today. Coffee can be bought in one
        season’s dates and processed after them, so compare steps with that in mind.
      </p>
      <Steps title="Cherry, from farmer to processing" steps={cherry} />
      <Steps title="Dry parchment and milling, from bagging onward" steps={parchment} />

      <Section title="Cherry used per kilo of parchment">
        <p className="text-sm text-muted">
          Only bagging where the cherry used was recorded. Milling into green coffee shows above
          where the cooperative’s own dry mill records it.
        </p>
        {t.yields.length === 0 ? (
          <Empty title="No bagging with its cherry recorded" />
        ) : (
          <Rows
            caption="Cherry used per kilo of parchment, by grade"
            head={['Grade', 'Cherry', 'Parchment', 'Cherry per kg']}
            rows={t.yields.map((y) => [
              y.grade_name ?? 'Not by grade',
              kilos(y.cherry_kg),
              kilos(y.parchment_kg),
              y.cherry_per_parchment_kg,
            ])}
          />
        )}
      </Section>

      <Section title="Records changed or questioned">
        <dl className={GRID}>
          <Stat
            label="Reversed deliveries"
            value={String(c.reversed_deliveries)}
            hint={kilos(c.reversed_kg)}
          />
          <Stat label="Refused late deliveries" value={String(c.refused_late_deliveries)} />
          <Stat label="Late deliveries waiting" value={String(c.late_deliveries_waiting)} />
          <Stat
            label="Corrected weighings"
            value={String(c.corrected_weighings)}
            hint={`Net change ${kilos(c.corrected_kg)}`}
          />
          <Stat
            label="Farmer pickups short"
            value={String(c.pickup_losses)}
            hint={kilos(c.pickup_lost_kg)}
          />
          <Stat label="Loads short" value={String(c.load_losses)} />
          <Stat label="Stock counts off" value={String(c.count_differences)} />
        </dl>
      </Section>

      <Records
        title="Corrected weighings"
        total={c.corrected_weighings}
        head={['Corrected', 'Slip', 'Station', 'Before', 'After', 'Reason']}
        rows={t.corrections.map((x) => [
          day(x.corrected_at),
          x.slip_number,
          x.station,
          x.before_kg ? kilos(x.before_kg) : '—',
          x.after_kg ? kilos(x.after_kg) : '—',
          x.reason,
        ])}
      />
      <Records
        title="Loads that arrived short"
        total={c.load_losses}
        head={['Sent on', 'Slip', 'From', 'To', 'Sent', 'Received', 'Lost', 'Decision']}
        rows={t.losses.map((x) => [
          day(x.dispatched_at),
          x.slip_number,
          x.from_site,
          x.to_site,
          kilos(x.sent_kg),
          kilos(x.received_kg),
          kilos(x.lost_kg),
          statusLabel(x.status),
        ])}
      />
      <Records
        title="Stock counts that differ from the books"
        total={c.count_differences}
        head={['Counted', 'Station', 'Coffee', 'Books', 'Counted', 'Difference', 'Decision']}
        rows={t.count_differences.map((x) => [
          day(x.counted_at),
          x.station,
          [formLabel(x.coffee_form), x.grade_name].filter(Boolean).join(' · '),
          kilos(x.book_kg),
          kilos(x.counted_kg),
          kilos(x.diff_kg),
          statusLabel(x.status),
        ])}
      />
    </div>
  );
}

function Steps({ title, steps }: { title: string; steps: Step[] }) {
  return (
    <Section title={title}>
      <dl className={GRID}>
        {steps.map((s) => (
          <Stat key={s.label} label={s.label} value={kilos(s.kg)} hint={s.note} />
        ))}
      </dl>
    </Section>
  );
}

function Records({
  title,
  total,
  head,
  rows,
}: {
  title: string;
  total: number;
  head: string[];
  rows: string[][];
}) {
  return (
    <Section title={title}>
      {rows.length === 0 ? (
        <Empty title="None" />
      ) : (
        <>
          {total > rows.length ? (
            <p className="text-sm text-muted">
              The newest {rows.length} of {total}.
            </p>
          ) : null}
          <Rows caption={title} head={head} rows={rows} />
        </>
      )}
    </Section>
  );
}

function Rows({ caption, head, rows }: { caption: string; head: string[]; rows: string[][] }) {
  return (
    <Table caption={caption}>
      <thead>
        <tr>
          {head.map((h) => (
            <th key={h} scope="col" className={TH}>
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((r, i) => (
          <tr key={i}>
            {r.map((v, j) =>
              j === 0 ? (
                <th key={j} scope="row" className={`${TD} font-medium`}>
                  {v}
                </th>
              ) : (
                <td key={j} className={TD}>
                  {v}
                </td>
              ),
            )}
          </tr>
        ))}
      </tbody>
    </Table>
  );
}
