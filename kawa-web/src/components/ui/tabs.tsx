'use client';

import { useId, useRef, type KeyboardEvent, type ReactNode } from 'react';

export interface TabItem {
  id: string;
  label: string;
  /** A small number beside the label, such as how many are waiting. Left out when undefined. */
  count?: number;
  content: ReactNode;
}

/**
 * Tabs, following the WAI-ARIA tabs pattern: the row is a tablist, only the
 * selected tab is in the tab order, and the arrow keys, Home and End move
 * between them (selection follows focus). Only the selected panel is rendered.
 *
 * It is controlled: the page owns which tab is open, so it can also open one
 * from elsewhere. It does not fetch anything and holds no state of its own.
 */
export function Tabs({
  label,
  items,
  value,
  onChange,
}: {
  /** Names the group of tabs for assistive technology. */
  label: string;
  items: TabItem[];
  value: string;
  onChange: (id: string) => void;
}) {
  const base = useId();
  const buttons = useRef<Record<string, HTMLButtonElement | null>>({});
  const selected = items.find((i) => i.id === value) ?? items[0];
  if (!selected) return null;

  const tabId = (id: string) => `${base}-tab-${id}`;
  const panelId = (id: string) => `${base}-panel-${id}`;

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const at = items.findIndex((i) => i.id === selected?.id);
    let next = -1;
    if (event.key === 'ArrowRight') next = (at + 1) % items.length;
    else if (event.key === 'ArrowLeft') next = (at - 1 + items.length) % items.length;
    else if (event.key === 'Home') next = 0;
    else if (event.key === 'End') next = items.length - 1;
    if (next < 0) return;
    event.preventDefault();
    const target = items[next];
    if (!target) return;
    onChange(target.id);
    buttons.current[target.id]?.focus();
  }

  return (
    <div>
      <div
        role="tablist"
        aria-label={label}
        onKeyDown={onKeyDown}
        className="flex gap-1 overflow-x-auto border-b border-line print:hidden"
      >
        {items.map((item) => {
          const active = item.id === selected.id;
          return (
            <button
              key={item.id}
              ref={(el) => {
                buttons.current[item.id] = el;
              }}
              type="button"
              role="tab"
              id={tabId(item.id)}
              aria-selected={active}
              aria-controls={panelId(item.id)}
              tabIndex={active ? 0 : -1}
              onClick={() => onChange(item.id)}
              className={`-mb-px flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-[15px] font-semibold transition-colors ${
                active
                  ? 'border-brand text-brand-dark'
                  : 'border-transparent text-muted hover:text-ink'
              }`}
            >
              {item.label}
              {item.count !== undefined ? (
                <span
                  className={`rounded-full px-2 py-0.5 text-xs font-bold ${
                    active ? 'bg-brand text-white' : 'bg-brand-soft text-brand-dark'
                  }`}
                >
                  {item.count}
                </span>
              ) : null}
            </button>
          );
        })}
      </div>
      <div
        role="tabpanel"
        id={panelId(selected.id)}
        aria-labelledby={tabId(selected.id)}
        tabIndex={0}
        className="pt-5"
      >
        {selected.content}
      </div>
    </div>
  );
}
