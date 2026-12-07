import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/layout';
import type { StockOnHandLine } from '@/lib/models';
import { kgText, sharePercent, stageTotals } from '@/lib/stock';

/**
 * How much the station holds and where it is along the way: cherry waiting, dried coffee in its
 * categories, and anything else. A bar shows the shares; every figure is also written out, so the
 * bar is only a picture.
 */
export function Hero({
  lines,
  totalKg,
  sacks,
}: {
  lines: StockOnHandLine[];
  totalKg: string;
  sacks: { n: number; known: boolean };
}) {
  const t = stageTotals(lines);
  const held = t.cherryKg + t.driedKg + t.otherKg;
  const stages = [
    { label: 'Cherry', kg: t.cherryKg, swatch: 'bg-amber-500' },
    { label: 'Dried coffee', kg: t.driedKg, swatch: 'bg-brand' },
    ...(t.otherKg > 0 ? [{ label: 'Other', kg: t.otherKg, swatch: 'bg-sky-500' }] : []),
  ];
  return (
    <section
      className="rounded-card border border-line bg-white p-6 text-ink shadow-sm"
      aria-labelledby="held-heading"
    >
      <h2 id="held-heading" className="text-sm font-semibold text-muted">
        Held now
      </h2>
      <p className="mt-1 text-4xl font-extrabold tracking-tight">{kgText(totalKg)}</p>
      <p className="mt-1 text-sm text-muted">
        {sacks.known
          ? `${sacks.n} sacks of dried coffee`
          : `At least ${sacks.n} sacks of dried coffee`}
      </p>
      {held > 0 ? (
        <div className="mt-5 flex h-2.5 overflow-hidden rounded-full bg-line/50" aria-hidden="true">
          {stages.map((s) =>
            s.kg > 0 ? (
              <div
                key={s.label}
                className={s.swatch}
                style={{ width: `${sharePercent(s.kg, held)}%` }}
              />
            ) : null,
          )}
        </div>
      ) : null}
      <dl className="mt-4 flex flex-wrap gap-x-8 gap-y-2">
        {stages.map((s) => (
          <div key={s.label}>
            <dt className="flex items-center gap-2 text-xs font-semibold text-muted">
              <span
                aria-hidden="true"
                className={`inline-block h-2.5 w-2.5 rounded-full ${s.swatch}`}
              />
              {s.label}
            </dt>
            <dd className="text-lg font-bold">
              {kgText(String(s.kg))}{' '}
              <span className="text-xs font-medium text-muted">{sharePercent(s.kg, held)}%</span>
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

/** The dried coffee, one row for each category it was weighed into: the part of the stock that goes out and is sold. */
export function CategoryCard({ lines }: { lines: StockOnHandLine[] }) {
  const dried = lines.filter((l) => l.coffee_form === 'dry_parchment');
  const total = dried.reduce((n, l) => n + (Number(l.kg) || 0), 0);
  return (
    <Card heading="Dried coffee by category">
      {dried.length === 0 ? (
        <p className="text-sm text-muted">
          Nothing has been weighed into categories yet. Use “Weigh into categories” once the coffee
          is dry.
        </p>
      ) : (
        <ul className="flex flex-col gap-4">
          {dried.map((l) => {
            const share = sharePercent(Number(l.kg) || 0, total);
            const free = Math.max(0, (Number(l.kg) || 0) - (Number(l.reserved_kg) || 0));
            return (
              <li key={l.grade_id ?? 'none'}>
                <div className="flex items-baseline justify-between gap-3">
                  <span className="text-base font-bold text-ink">{l.grade_name ?? 'No grade'}</span>
                  <span className="text-base font-bold text-ink">{kgText(l.kg)}</span>
                </div>
                <div
                  className="mt-1.5 h-2 overflow-hidden rounded-full bg-brand-soft"
                  aria-hidden="true"
                >
                  <div className="h-full rounded-full bg-brand" style={{ width: `${share}%` }} />
                </div>
                <p className="mt-1 text-xs text-muted">
                  {share}% of the dried coffee ·{' '}
                  {l.sacks !== null ? `${l.sacks} sacks` : 'sacks not counted yet'}
                  {Number(l.reserved_kg) > 0
                    ? ` · ${kgText(l.reserved_kg)} waiting for approval, ${kgText(String(free))} free`
                    : ''}
                </p>
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}

export interface AttentionItem {
  key: string;
  text: string;
  action: string;
  onPress: () => void;
}

/** What waits for the person looking at the page: send-outs to approve, sales to price, counts to decide. */
export function AttentionCard({ items }: { items: AttentionItem[] }) {
  return (
    <Card heading="Needs your attention">
      {items.length === 0 ? (
        <p className="text-sm text-muted">Nothing is waiting for you.</p>
      ) : (
        <ul className="flex flex-col gap-3">
          {items.map((i) => (
            <li key={i.key} className="flex items-center justify-between gap-3">
              <span className="text-sm font-semibold text-ink">{i.text}</span>
              <Button size="sm" variant="secondary" onPress={i.onPress}>
                {i.action}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
