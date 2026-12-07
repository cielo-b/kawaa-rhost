import { Empty } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import type { OversightCoffeeRow, OversightMembers, OversightStructure } from '@/lib/models';
import { coffeeTotals, formLabel, kilos, money, siteTypeLabel } from '@/lib/oversight';

import { Section } from './section';
import { Stat } from './stat';

const GRID = 'grid gap-3 sm:grid-cols-2 lg:grid-cols-4';

export function Coffee({
  rows,
  deliveries,
  currency,
}: {
  rows: OversightCoffeeRow[];
  deliveries: number;
  currency: string;
}) {
  return (
    <Section title="Coffee by grade">
      <dl className={GRID}>
        <Stat label="Deliveries from farmers" value={deliveries.toLocaleString('en-US')} />
      </dl>
      {rows.length === 0 ? (
        <Empty title="No coffee recorded" />
      ) : (
        <Table caption="Kilos by form and grade of coffee">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                Form
              </th>
              <th scope="col" className={TH}>
                Grade
              </th>
              {[
                'Bought from farmers',
                'Paid for it',
                'Processed or added',
                'Sold',
                'In stock now',
              ].map((h) => (
                <th key={h} scope="col" className={`${TH} text-right`}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={`${r.coffee_form}-${r.grade_code ?? ''}`}>
                <th scope="row" className={`${TD} font-medium`}>
                  {formLabel(r.coffee_form)}
                </th>
                <td className={TD}>
                  {r.grade_name ?? <span className="text-muted">Not by grade</span>}
                </td>
                {[
                  kilos(r.bought_kg),
                  money(r.bought_amount, currency),
                  kilos(r.added_kg),
                  kilos(r.sold_kg),
                  kilos(r.stock_kg),
                ].map((v, i) => (
                  <td key={i} className={`${TD} text-right`}>
                    {v}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
          <tfoot>
            {coffeeTotals(rows).map((t) => (
              <tr key={t.form} className="bg-brand-soft/40">
                <th scope="row" colSpan={2} className={`${TD} font-bold text-ink`}>
                  Total {formLabel(t.form).toLowerCase()}
                </th>
                {[
                  kilos(String(t.bought)),
                  money(String(t.paid), currency),
                  kilos(String(t.added)),
                  kilos(String(t.sold)),
                  kilos(String(t.stock)),
                ].map((v, i) => (
                  <td key={i} className={`${TD} text-right font-bold text-ink`}>
                    {v}
                  </td>
                ))}
              </tr>
            ))}
          </tfoot>
        </Table>
      )}
    </Section>
  );
}

export function Members({ members }: { members: OversightMembers }) {
  return (
    <Section title="Members and farmers">
      <dl className={GRID}>
        <Stat label="Farmers registered" value={String(members.total)} />
        <Stat label="Members" value={String(members.members)} />
        <Stat label="Not members" value={String(members.non_members)} />
        <Stat label="Applied to join" value={String(members.applicants)} />
        <Stat label="Women" value={String(members.women)} />
        <Stat label="Men" value={String(members.men)} />
        <Stat label="Other or not said" value={String(members.other_gender)} />
        <Stat label="Delivered coffee" value={String(members.delivering)} />
      </dl>
    </Section>
  );
}

export function Structure({ structure }: { structure: OversightStructure }) {
  return (
    <Section title="Structure">
      <dl className={GRID}>
        {structure.sites.map((s) => (
          <Stat key={s.type} label={siteTypeLabel(s.type)} value={String(s.count)} />
        ))}
        <Stat label="Active agents" value={String(structure.agents)} />
      </dl>
    </Section>
  );
}
