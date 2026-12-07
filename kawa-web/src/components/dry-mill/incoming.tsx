import { Button } from '@/components/ui/button';
import { Empty } from '@/components/ui/layout';
import type { DryMillIncoming } from '@/lib/models';
import { formLabel, kilos } from '@/lib/oversight';

/** Coffee the washing stations have sent that nobody has weighed in yet, one card per transfer. */
export function Incoming({
  transfers,
  mayRecord,
  onReceive,
}: {
  transfers: DryMillIncoming[];
  mayRecord: boolean;
  onReceive: (transfer: DryMillIncoming) => void;
}) {
  if (transfers.length === 0) {
    return (
      <Empty
        title="Nothing waiting to be received"
        hint="When a washing station sends coffee here and it is approved, it appears in this list."
      />
    );
  }
  return (
    <ul className="grid gap-3 lg:grid-cols-2">
      {transfers.map((t) => {
        const total = t.lines.reduce((n, l) => n + Number(l.kg), 0);
        const sacks = t.lines.reduce((n, l) => n + l.sacks, 0);
        return (
          <li
            key={t.request_id}
            className="flex flex-col gap-3 rounded-card border border-line bg-white p-4"
          >
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h3 className="font-bold text-ink">{t.from_site}</h3>
                <p className="text-sm text-muted">
                  Sent {new Date(t.sent_at).toLocaleDateString()}
                  {t.reference ? ` · ${t.reference}` : ''}
                </p>
              </div>
              <p className="text-right">
                <span className="block text-xl font-semibold text-ink">{kilos(String(total))}</span>
                <span className="block text-xs text-muted">{sacks} sacks</span>
              </p>
            </div>
            <ul className="divide-y divide-line rounded-field border border-line text-sm">
              {t.lines.map((l) => (
                <li key={l.line_no} className="flex justify-between gap-3 px-3 py-2">
                  <span>
                    {l.grade_name ?? 'Not by grade'} · {formLabel(l.coffee_form).toLowerCase()}
                  </span>
                  <span className="font-medium text-ink">{kilos(l.kg)}</span>
                </li>
              ))}
            </ul>
            {mayRecord ? (
              <div className="mt-auto">
                <Button block onPress={() => onReceive(t)}>
                  Weigh in and receive<span className="sr-only"> from {t.from_site}</span>
                </Button>
              </div>
            ) : null}
          </li>
        );
      })}
    </ul>
  );
}
