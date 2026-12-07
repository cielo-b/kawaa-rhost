'use client';

import { Button } from '@/components/ui/button';
import { paymentRanges, type DayRange } from '@/lib/labour';

const FIELD = 'rounded-field border border-line bg-white px-3 py-2 text-sm font-normal text-ink';

/** Which days' payments to list: a quick choice, or any two dates. */
export function PaymentDates({
  value,
  onChange,
}: {
  value: DayRange;
  onChange: (range: DayRange) => void;
}) {
  return (
    <div className="flex flex-wrap items-end gap-3">
      <div role="group" aria-label="Quick dates" className="flex flex-wrap gap-2">
        {paymentRanges().map(({ label, range }) => {
          const active = range.from === value.from && range.to === value.to;
          return (
            <Button
              key={label}
              size="sm"
              variant={active ? 'primary' : 'ghost'}
              onPress={() => onChange(range)}
            >
              {label}
              {active ? <span className="sr-only"> (selected)</span> : null}
            </Button>
          );
        })}
      </div>
      <label className="flex items-center gap-1.5 text-sm font-semibold text-ink">
        From
        <input
          type="date"
          value={value.from}
          max={value.to || undefined}
          onChange={(e) => onChange({ ...value, from: e.target.value })}
          className={FIELD}
        />
      </label>
      <label className="flex items-center gap-1.5 text-sm font-semibold text-ink">
        To
        <input
          type="date"
          value={value.to}
          min={value.from || undefined}
          onChange={(e) => onChange({ ...value, to: e.target.value })}
          className={FIELD}
        />
      </label>
    </div>
  );
}
