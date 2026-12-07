/** Whether a cooperative mills its own parchment. Only the platform administrator is offered it. */
export function DryMillOption({
  checked,
  onChange,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <label className="flex cursor-pointer items-start gap-3 rounded-field border border-line px-3 py-2">
      <input
        type="checkbox"
        className="mt-1 size-4 shrink-0 accent-[var(--color-brand)]"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
      />
      <span>
        <span className="block text-sm font-semibold text-ink">
          This cooperative has a dry mill
        </span>
        <span className="block text-xs text-muted">
          Adds a dry mill site if it has none, and offers the Dry Mill Storekeeper role and the
          screen for receiving parchment and recording the green coffee milled from it.
        </span>
      </span>
    </label>
  );
}
