'use client';

import { SearchSelect } from './search-select';
import type { SearchGroup, SearchOption } from '@/lib/search-select';

/**
 * How many options a list may have and still be the browser's own dropdown. Past this it is searched
 * instead: ten is about what fits on screen, and beyond it scrolling is slower than typing.
 */
export const SEARCH_THRESHOLD = 10;

export interface SelectProps {
  value: string;
  onChange: (value: string) => void;
  options?: SearchOption[];
  groups?: SearchGroup[];
  /** Adds an empty choice with this wording, so the select can be left unset or cleared. */
  placeholder?: string;
  id?: string;
  name?: string;
  className?: string;
  disabled?: boolean;
  onBlur?: () => void;
  /** Force searching on or off. Left out, a long list is searched and a short one is not. */
  search?: boolean;
  'aria-label'?: string;
  'aria-invalid'?: boolean;
  'aria-describedby'?: string;
}

/** Whether a list this long should be searched. The empty choice does not count towards the length. */
export function shouldSearch(count: number, force?: boolean): boolean {
  return force ?? count > SEARCH_THRESHOLD;
}

/**
 * A select for any list. A short one is the browser's own dropdown, which is the best there is for a
 * handful of choices; a long one can be searched by typing, so nobody scrolls through hundreds of
 * names. The two look the same and take the same props, so a list that grows needs no change.
 */
export function Select({
  value,
  onChange,
  options = [],
  groups = [],
  placeholder,
  search,
  className,
  ...rest
}: SelectProps) {
  const count = options.length + groups.reduce((sum, g) => sum + g.options.length, 0);
  const empty = placeholder === undefined ? [] : [{ value: '', label: placeholder }];

  if (shouldSearch(count, search)) {
    return (
      <SearchSelect
        value={value}
        onChange={onChange}
        options={[...empty, ...options]}
        groups={groups}
        placeholder={placeholder}
        className={className}
        {...rest}
      />
    );
  }
  return (
    <select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className={className}
      {...rest}
    >
      {empty.map((o) => (
        <option key="empty" value={o.value}>
          {o.label}
        </option>
      ))}
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
      {groups.map((g) => (
        <optgroup key={g.label} label={g.label}>
          {g.options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  );
}
