import { useState } from 'react';

import { Empty, Loading } from '@/components/ui/layout';
import { REGULATOR_SCOPES, type Organization, type RegulatorScope } from '@/lib/models';

/** Cooperative id -> the kinds of data a regulator may see of it. */
export type AccessChoice = Record<string, RegulatorScope[]>;

/** Which cooperatives a regulator oversees and what it may view of each. Presentational: the page owns the choice. */
export function RegulatorAccessPicker({
  cooperatives,
  loading,
  value,
  onChange,
}: {
  cooperatives: Organization[];
  loading: boolean;
  value: AccessChoice;
  onChange: (next: AccessChoice) => void;
}) {
  const [filter, setFilter] = useState('');
  if (loading) return <Loading label="Loading cooperatives…" />;
  if (cooperatives.length === 0) return <Empty title="There are no cooperatives to oversee yet." />;
  const needle = filter.trim().toLowerCase();
  const shown = cooperatives.filter((c) => c.name.toLowerCase().includes(needle));
  const ticked = Object.values(value).filter((scopes) => scopes.length > 0).length;
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <input
          type="search"
          aria-label="Filter cooperatives by name"
          placeholder="Filter cooperatives"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          onKeyDown={(e) => {
            // Enter here filters; it must not submit or step the surrounding form.
            if (e.key === 'Enter') e.preventDefault();
          }}
          className="w-full max-w-sm rounded-field border border-line bg-white px-3 py-2 text-sm"
        />
        <p className="text-sm text-muted" role="status">
          {ticked} chosen · showing {shown.length} of {cooperatives.length}
        </p>
      </div>
      {shown.length === 0 ? <Empty title="No cooperative matches that name" /> : null}
      {shown.map((coop) => {
        const chosen = value[coop.id] ?? [];
        return (
          <fieldset key={coop.id} className="rounded-field border border-line p-3">
            <legend className="px-1 text-sm font-semibold text-ink">{coop.name}</legend>
            <div className="mb-2 flex gap-3 text-sm">
              <button
                type="button"
                className="font-semibold text-brand-dark underline disabled:no-underline disabled:opacity-40"
                disabled={chosen.length === REGULATOR_SCOPES.length}
                aria-label={`Check all for ${coop.name}`}
                onClick={() =>
                  onChange({ ...value, [coop.id]: REGULATOR_SCOPES.map((x) => x.value) })
                }
              >
                Check all
              </button>
              <button
                type="button"
                className="font-semibold text-brand-dark underline disabled:no-underline disabled:opacity-40"
                disabled={chosen.length === 0}
                aria-label={`Uncheck all for ${coop.name}`}
                onClick={() => onChange({ ...value, [coop.id]: [] })}
              >
                Uncheck all
              </button>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
              {REGULATOR_SCOPES.map((scope) => (
                <label key={scope.value} className="flex items-start gap-2 text-sm">
                  <input
                    type="checkbox"
                    className="mt-1"
                    checked={chosen.includes(scope.value)}
                    onChange={(e) =>
                      onChange({
                        ...value,
                        [coop.id]: e.target.checked
                          ? [...chosen, scope.value]
                          : chosen.filter((x) => x !== scope.value),
                      })
                    }
                  />
                  <span>
                    <span className="text-ink">{scope.label}</span>
                    <span className="block text-xs text-muted">{scope.hint}</span>
                  </span>
                </label>
              ))}
            </div>
          </fieldset>
        );
      })}
    </div>
  );
}

/** The request body for a choice, leaving out cooperatives with nothing ticked. */
export function grantsOf(choice: AccessChoice) {
  return Object.entries(choice)
    .filter(([, scopes]) => scopes.length > 0)
    .map(([cooperative_id, scopes]) => ({ cooperative_id, scopes }));
}
