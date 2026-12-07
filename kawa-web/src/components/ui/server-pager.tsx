import { PAGE_SIZES } from '@/lib/pagination';

/**
 * Previous / next for a list the server pages by cursor, with how many rows a page holds. The API
 * does not count the whole list, so this says which page you are on, not how many there are.
 * Hidden while the whole list fits on the first page.
 */
export function ServerPager({
  page,
  hasPrevious,
  hasNext,
  size,
  shown,
  busy,
  onPrevious,
  onNext,
  onSize,
  noun,
}: {
  page: number;
  hasPrevious: boolean;
  hasNext: boolean;
  size: number;
  /** Rows on this page. */
  shown: number;
  busy: boolean;
  onPrevious: () => void;
  onNext: () => void;
  onSize: (size: number) => void;
  noun: string;
}) {
  if (!hasPrevious && !hasNext) return null;
  const btn =
    'rounded-field border border-line bg-white px-3 py-1.5 text-sm font-semibold text-ink hover:bg-brand-soft disabled:cursor-not-allowed disabled:opacity-40';
  return (
    <nav
      aria-label="Pages"
      className="mt-4 flex flex-wrap items-center justify-between gap-3 text-sm"
    >
      <p className="text-muted" role="status">
        Page {page} · {shown} {noun}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className={btn} disabled={!hasPrevious || busy} onClick={onPrevious}>
          Previous
        </button>
        <button type="button" className={btn} disabled={!hasNext || busy} onClick={onNext}>
          Next
        </button>
        <label className="ml-2 flex items-center gap-1.5 text-muted">
          <span>Per page</span>
          <select
            value={size}
            onChange={(e) => onSize(Number(e.target.value))}
            className="rounded-field border border-line bg-white px-2 py-1.5 font-semibold text-ink"
          >
            {PAGE_SIZES.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </label>
      </div>
    </nav>
  );
}
