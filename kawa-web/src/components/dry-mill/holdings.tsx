import { Empty } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { millHoldings } from '@/lib/dry-mill';
import type { DryMillLine } from '@/lib/models';
import { formLabel, kilos } from '@/lib/oversight';

/** What the mill holds: parchment waiting to be milled beside the green coffee, screen by screen. */
export function Holdings({ stock }: { stock: DryMillLine[] }) {
  const { parchment, green, other, parchmentKg, greenKg } = millHoldings(stock);
  return (
    <div className="grid items-start gap-5 lg:grid-cols-2">
      <Held
        title="Parchment waiting to be milled"
        column="Grade"
        lines={parchment}
        total={parchmentKg}
        empty="Receive coffee from a washing station to fill this."
      />
      <Held
        title="Green coffee by screen"
        column="Screen"
        lines={green}
        total={greenKg}
        share
        empty="Green coffee appears here after a milling."
      />
      {other.length > 0 ? (
        <Held
          title="Other coffee"
          column="Coffee"
          lines={other.map((l) => ({
            ...l,
            grade_name: [formLabel(l.coffee_form), l.grade_name].filter(Boolean).join(' · '),
          }))}
          total={other.reduce((n, l) => n + Number(l.kg), 0)}
          empty=""
        />
      ) : null}
    </div>
  );
}

function Held({
  title,
  column,
  lines,
  total,
  share = false,
  empty,
}: {
  title: string;
  column: string;
  lines: DryMillLine[];
  total: number;
  /** Show each line's part of the total. */
  share?: boolean;
  empty: string;
}) {
  return (
    <section aria-label={title} className="flex flex-col gap-2">
      <h3 className="text-sm font-bold text-ink">{title}</h3>
      {lines.length === 0 ? (
        <Empty title="None held" hint={empty} />
      ) : (
        <Table caption={title}>
          <thead>
            <tr>
              <th scope="col" className={TH}>
                {column}
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Kg
              </th>
              <th scope="col" className={`${TH} text-right`}>
                Sacks
              </th>
              {share ? (
                <th scope="col" className={`${TH} text-right`}>
                  Share
                </th>
              ) : null}
            </tr>
          </thead>
          <tbody>
            {lines.map((l) => (
              <tr key={`${l.coffee_form}-${l.grade_id ?? ''}`}>
                <th scope="row" className={`${TD} font-medium`}>
                  {l.grade_name ?? 'Not by grade'}
                </th>
                <td className={`${TD} text-right`}>{kilos(l.kg)}</td>
                <td className={`${TD} text-right`}>{l.sacks}</td>
                {share ? (
                  <td className={`${TD} text-right text-muted`}>
                    {total > 0 ? `${((Number(l.kg) / total) * 100).toFixed(0)}%` : '—'}
                  </td>
                ) : null}
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr className="bg-brand-soft/40">
              <th scope="row" className={`${TD} font-bold text-ink`}>
                Total
              </th>
              <td className={`${TD} text-right font-bold text-ink`}>{kilos(String(total))}</td>
              <td className={`${TD} text-right font-bold text-ink`}>
                {lines.reduce((n, l) => n + l.sacks, 0)}
              </td>
              {share ? <td className={TD} /> : null}
            </tr>
          </tfoot>
        </Table>
      )}
    </section>
  );
}
