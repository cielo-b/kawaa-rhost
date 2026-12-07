'use client';

import { useEffect, useId, useState, type KeyboardEvent } from 'react';

import {
  flatten,
  labelOf,
  matching,
  type Row,
  type SearchGroup,
  type SearchOption,
} from '@/lib/search-select';

/** The most options drawn at once. Past this a person narrows the list by typing, not by scrolling. */
const MAX_SHOWN = 100;

const DEFAULT_CLASS =
  'w-full rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink';

export interface SearchSelectProps {
  value: string;
  onChange: (value: string) => void;
  options?: SearchOption[];
  groups?: SearchGroup[];
  id?: string;
  name?: string;
  className?: string;
  disabled?: boolean;
  /** What to show while nothing is chosen. */
  placeholder?: string;
  onBlur?: () => void;
  'aria-label'?: string;
  'aria-invalid'?: boolean;
  'aria-describedby'?: string;
}

/**
 * A select that can be searched, for a list too long to scroll: type part of a name to narrow it, then
 * pick with the mouse or with the arrow keys and Enter.
 *
 * It follows the WAI-ARIA editable combobox pattern: the text box has the combobox role and points at
 * the option that is active, so a screen reader reads each as the arrow keys move. Escape closes the
 * list without choosing, and does not also close a dialog the select sits in. Options are drawn at most
 * `MAX_SHOWN` at a time.
 *
 * Use `Select` rather than this directly: it keeps a short list as the browser's own dropdown.
 */
export function SearchSelect({
  value,
  onChange,
  options = [],
  groups = [],
  id,
  name,
  className = DEFAULT_CLASS,
  disabled = false,
  placeholder = '',
  onBlur,
  ...aria
}: SearchSelectProps) {
  const base = useId();
  const listId = `${base}-list`;
  const optionId = (i: number) => `${base}-opt-${i}`;

  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);

  const rows = flatten(options, groups);
  const found = matching(rows, query);
  const shown = found.slice(0, MAX_SHOWN);
  const chosen = labelOf(rows, value, placeholder);

  // Keep the active option in view as the arrow keys move through a long list.
  useEffect(() => {
    if (!open) return;
    document.getElementById(`${base}-opt-${active}`)?.scrollIntoView?.({ block: 'nearest' });
  }, [open, active, base]);

  const openList = () => {
    if (open || disabled) return;
    setQuery('');
    setOpen(true);
    setActive(
      Math.max(
        0,
        rows.findIndex((r) => r.option.value === value),
      ),
    );
  };
  const close = () => {
    setOpen(false);
    setQuery('');
  };
  const choose = (row: Row | undefined) => {
    if (!row) return;
    onChange(row.option.value);
    close();
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault();
        if (!open) openList();
        else setActive((a) => Math.min(a + 1, shown.length - 1));
        break;
      case 'ArrowUp':
        e.preventDefault();
        if (!open) openList();
        else setActive((a) => Math.max(a - 1, 0));
        break;
      case 'Enter':
        if (open) {
          e.preventDefault(); // choosing must not also submit the form it sits in
          choose(shown[active]);
        }
        break;
      case 'Escape':
        if (open) {
          e.preventDefault(); // closes the list only, not a dialog around it
          e.stopPropagation();
          close();
        }
        break;
      case 'Tab':
        close();
        break;
    }
  };

  // The options shown, in runs that share a heading, so each group can be drawn as a group.
  const segments: { group: string | null; items: { row: Row; i: number }[] }[] = [];
  shown.forEach((row, i) => {
    const last = segments[segments.length - 1];
    if (last && last.group === row.group) last.items.push({ row, i });
    else segments.push({ group: row.group, items: [{ row, i }] });
  });

  const optionRow = ({ row, i }: { row: Row; i: number }) => (
    <div
      key={row.option.value + i}
      id={optionId(i)}
      role="option"
      aria-selected={row.option.value === value}
      // Pressing must not move focus out of the text box, or the list would close first.
      onMouseDown={(e) => e.preventDefault()}
      onClick={() => choose(row)}
      onMouseMove={() => setActive(i)}
      className={`cursor-pointer px-3 py-2 text-sm ${
        i === active ? 'bg-brand-soft text-brand-dark' : 'text-ink'
      } ${row.option.value === value ? 'font-semibold' : ''}`}
    >
      {row.option.label}
      {row.option.hint ? (
        <span className="ml-2 text-xs font-normal text-muted">{row.option.hint}</span>
      ) : null}
    </div>
  );

  return (
    <div className="relative">
      <input
        id={id}
        name={name}
        type="text"
        role="combobox"
        autoComplete="off"
        spellCheck={false}
        disabled={disabled}
        // Expanded means there is a list of options; with no match there is only a message.
        aria-expanded={open && shown.length > 0}
        aria-controls={open && shown.length > 0 ? listId : undefined}
        aria-autocomplete="list"
        aria-activedescendant={open && shown.length > 0 ? optionId(active) : undefined}
        aria-label={aria['aria-label']}
        aria-invalid={aria['aria-invalid']}
        aria-describedby={aria['aria-describedby']}
        placeholder={open ? chosen || 'Type to search' : undefined}
        value={open ? query : chosen}
        className={`${className} pr-9`}
        onClick={openList}
        onChange={(e) => {
          setQuery(e.target.value);
          setActive(0);
          setOpen(true);
        }}
        onKeyDown={onKeyDown}
        onBlur={() => {
          close();
          onBlur?.();
        }}
      />
      <svg
        viewBox="0 0 24 24"
        className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-muted"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <path d="M6 9l6 6 6-6" />
      </svg>

      {open ? (
        <div className="absolute z-30 mt-1 max-h-64 w-full overflow-y-auto rounded-field border border-line bg-white py-1 shadow-lg">
          {shown.length === 0 ? (
            <p role="status" className="px-3 py-2 text-sm text-muted">
              Nothing matches “{query}”.
            </p>
          ) : (
            <div id={listId} role="listbox" aria-label={aria['aria-label'] ?? 'Options'}>
              {segments.map((seg, n) =>
                seg.group === null ? (
                  seg.items.map(optionRow)
                ) : (
                  <div key={`${seg.group}-${n}`} role="group" aria-label={seg.group}>
                    <p
                      aria-hidden="true"
                      className="px-3 pt-2 pb-1 text-[11px] font-semibold tracking-wide text-muted uppercase"
                    >
                      {seg.group}
                    </p>
                    {seg.items.map(optionRow)}
                  </div>
                ),
              )}
            </div>
          )}
          {found.length > shown.length ? (
            <p className="border-t border-line px-3 py-2 text-xs text-muted">
              Showing the first {shown.length} of {found.length}. Keep typing to narrow the list.
            </p>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
