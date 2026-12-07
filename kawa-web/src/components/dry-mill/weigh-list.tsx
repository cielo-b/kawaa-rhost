import type { Weighed } from '@/lib/dry-mill';

const INPUT = 'w-full rounded-field border border-line bg-white px-3 py-2 text-sm';

/**
 * Every category listed with its kilos and sacks, as a washing station weighs: so much of A, so much
 * of B. What was not weighed is left empty.
 */
export function WeighList({
  title,
  items,
  value,
  onChange,
}: {
  title: string;
  items: { key: string; name: string; hint?: string }[];
  value: Weighed;
  onChange: (value: Weighed) => void;
}) {
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="text-sm font-bold text-ink">{title}</legend>
      <p className="text-xs text-muted">Leave empty what was not weighed.</p>
      {items.map((item) => {
        const w = value[item.key] ?? { kg: '', sacks: '' };
        const set = (patch: Partial<typeof w>) =>
          onChange({ ...value, [item.key]: { ...w, ...patch } });
        return (
          <div
            key={item.key}
            className="grid grid-cols-[minmax(0,1fr)_8rem_6rem] items-end gap-2 rounded-field border border-line px-3 py-2"
          >
            <span className="self-center">
              <span className="block text-sm font-semibold text-ink">{item.name}</span>
              {item.hint ? <span className="block text-xs text-muted">{item.hint}</span> : null}
            </span>
            <label className="text-xs text-muted">
              Kilos<span className="sr-only"> of {item.name}</span>
              <input
                inputMode="decimal"
                className={INPUT}
                value={w.kg}
                onChange={(e) => set({ kg: e.target.value })}
              />
            </label>
            <label className="text-xs text-muted">
              Sacks<span className="sr-only"> of {item.name}</span>
              <input
                inputMode="numeric"
                className={INPUT}
                value={w.sacks}
                onChange={(e) => set({ sacks: e.target.value })}
              />
            </label>
          </div>
        );
      })}
    </fieldset>
  );
}
