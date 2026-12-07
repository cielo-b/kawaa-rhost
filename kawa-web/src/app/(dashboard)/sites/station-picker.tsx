'use client';

import { errorText } from '@/components/ui/fields';
import type { Field } from '@/lib/form';
import type { StationChoice } from '@/lib/site-form';

/**
 * The washing station a site belongs to, as checkboxes of which only one is ticked: ticking another
 * moves the tick, and unticking leaves the site with none. Stations that share a branch cannot be
 * told apart by what is saved, so they tick together and say so.
 */
export function StationPicker({
  field,
  label,
  stations,
  hint,
}: {
  field: Field;
  label: string;
  stations: StationChoice[];
  hint: string;
}) {
  const shared = stations.some((s) => s.sharedWith);

  return (
    <fieldset
      className="flex flex-col gap-1.5 sm:col-span-2"
      aria-describedby={`f-${field.name}-hint`}
    >
      <legend className="mb-1.5 text-sm font-semibold text-ink">{label}</legend>
      <div className="grid gap-2 sm:grid-cols-2">
        {stations.map((s) => (
          <label
            key={s.id}
            className="flex cursor-pointer items-start gap-3 rounded-field border border-line px-3 py-2.5 has-checked:border-brand has-checked:bg-brand-soft"
          >
            <input
              type="checkbox"
              className="mt-1 size-4 shrink-0 accent-brand"
              checked={field.value === s.branchId}
              onChange={(e) => field.setValue(e.target.checked ? s.branchId : '')}
              onBlur={field.onBlur}
            />
            <span>
              <span className="block text-[15px] font-semibold text-ink">{s.name}</span>
              {s.sharedWith ? (
                <span className="block text-xs text-warn">Shares sites with {s.sharedWith}</span>
              ) : null}
            </span>
          </label>
        ))}
      </div>
      {field.errors.length > 0 ? (
        <p className="text-sm font-medium text-danger" role="alert">
          {field.errors.map(errorText).join(' ')}
        </p>
      ) : null}
      <p id={`f-${field.name}-hint`} className="text-sm text-muted">
        {hint}
        {shared
          ? ' Stations that share their sites are ticked together; to choose just one, use Separate on the Washing stations page.'
          : ''}
      </p>
    </fieldset>
  );
}
