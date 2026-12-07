/** Whether a regulator may keep its own minimum prices. Only the platform administrator is offered it. */
export function SetPricesOption({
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
          Allow this regulator to set minimum prices
        </span>
        <span className="block text-xs text-muted">
          It is warned when a cooperative it oversees buys below them. Cooperatives are not held to
          them and do not see them.
        </span>
      </span>
    </label>
  );
}
