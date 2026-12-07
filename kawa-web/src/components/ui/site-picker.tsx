'use client';

/**
 * The least a site has to be for this to draw it. Narrower than `Facility` on
 * purpose: a caller with only a season's sites to offer should not have to
 * pretend they are whole facilities.
 */
export interface PickableSite {
  id: string;
  code: string;
  name: string;
}

/**
 * Which sites a person works at. A checkbox list rather than a multi-select,
 * because an organization has few sites and every one must be easy to see and
 * tap. The chosen ids are controlled by the page, which keeps them as plain
 * state.
 */
export function SitePicker({
  sites,
  selected,
  onChange,
  label = 'Sites',
  hint,
  problem,
}: {
  sites: PickableSite[];
  selected: string[];
  onChange: (ids: string[]) => void;
  label?: string;
  hint?: string;
  problem?: string;
}) {
  const toggle = (id: string) =>
    onChange(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]);

  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-sm font-semibold text-ink">{label}</legend>
      {hint ? <p className="mb-1 text-sm text-muted">{hint}</p> : null}
      {sites.length === 0 ? (
        <p className="text-sm font-medium text-warn">
          No site to choose from yet. Add a site first, then come back.
        </p>
      ) : null}
      {sites.map((site) => (
        <label
          key={site.id}
          className="flex cursor-pointer items-center gap-3 rounded-field border border-line px-3 py-2.5 hover:bg-brand-soft/40"
        >
          <input
            type="checkbox"
            className="size-4 accent-brand"
            checked={selected.includes(site.id)}
            onChange={() => toggle(site.id)}
          />
          <span className="flex-1">
            <span className="block text-[15px] font-semibold text-ink">{site.name}</span>
            <span className="block text-xs text-muted">{site.code}</span>
          </span>
        </label>
      ))}
      {problem ? (
        <p className="text-sm font-medium text-danger" role="alert">
          {problem}
        </p>
      ) : null}
    </fieldset>
  );
}
