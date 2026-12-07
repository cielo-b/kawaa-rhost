'use client';

import Link from 'next/link';
import { useEffect, useId, useRef, useState } from 'react';

export interface MenuAction {
  label: string;
  /** Goes to a page. Give this or `onSelect`. */
  href?: string;
  onSelect?: () => void;
  danger?: boolean;
  disabled?: boolean;
}

/**
 * A "⋯" button that opens a small menu of actions, following the WAI-ARIA menu button pattern:
 * Enter, Space or the arrow keys open it, the arrows and Home/End move between items, Escape or a
 * click outside closes it and focus returns to the button. Presentational: the actions are props.
 */
export function ActionMenu({ label, actions }: { label: string; actions: MenuAction[] }) {
  const [open, setOpen] = useState(false);
  /** Where the menu sits on screen. Fixed, so a scrolling table around the button cannot clip it. */
  const [at, setAt] = useState<{ top: number; right: number } | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const items = useRef<(HTMLElement | null)[]>([]);
  const menuId = useId();

  useEffect(() => {
    if (!open) return;
    items.current.find((el) => el && !el.hasAttribute('aria-disabled'))?.focus();
    const away = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    const leave = () => setOpen(false);
    document.addEventListener('mousedown', away);
    window.addEventListener('scroll', leave, true);
    window.addEventListener('resize', leave);
    return () => {
      document.removeEventListener('mousedown', away);
      window.removeEventListener('scroll', leave, true);
      window.removeEventListener('resize', leave);
    };
  }, [open]);

  const close = () => {
    setOpen(false);
    button.current?.focus();
  };

  const enabled = () =>
    items.current.filter((el): el is HTMLElement => !!el && !el.hasAttribute('aria-disabled'));
  const move = (step: number) => {
    const list = enabled();
    const at = list.findIndex((el) => el === document.activeElement);
    list[(at + step + list.length) % list.length]?.focus();
  };

  return (
    <div ref={root} className="relative">
      <button
        ref={button}
        type="button"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        onClick={() => {
          const r = button.current?.getBoundingClientRect();
          if (r) setAt({ top: r.bottom + 4, right: window.innerWidth - r.right });
          setOpen(!open);
        }}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') {
            e.preventDefault();
            const r = button.current?.getBoundingClientRect();
            if (r) setAt({ top: r.bottom + 4, right: window.innerWidth - r.right });
            setOpen(true);
          }
        }}
        className="inline-flex size-9 items-center justify-center rounded-field border border-line bg-white text-lg font-bold text-brand-dark hover:bg-brand-soft"
      >
        <span aria-hidden="true">⋯</span>
      </button>
      {open ? (
        <div
          id={menuId}
          role="menu"
          aria-label={label}
          style={at ?? undefined}
          className="fixed z-50 min-w-48 rounded-card border border-line bg-white py-1 shadow-lg"
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault();
              close();
            } else if (e.key === 'ArrowDown') {
              e.preventDefault();
              move(1);
            } else if (e.key === 'ArrowUp') {
              e.preventDefault();
              move(-1);
            } else if (e.key === 'Home') {
              e.preventDefault();
              enabled()[0]?.focus();
            } else if (e.key === 'End') {
              e.preventDefault();
              enabled().at(-1)?.focus();
            } else if (e.key === 'Tab') {
              setOpen(false);
            }
          }}
        >
          {actions.map((a, i) => {
            const cls = `block w-full px-4 py-2 text-left text-sm font-semibold no-underline hover:bg-brand-soft focus:bg-brand-soft focus:outline-none ${
              a.danger ? 'text-danger' : 'text-ink'
            } ${a.disabled ? 'cursor-not-allowed opacity-50' : ''}`;
            return a.href && !a.disabled ? (
              <Link
                key={a.label}
                ref={(el) => {
                  items.current[i] = el;
                }}
                href={a.href}
                role="menuitem"
                className={cls}
              >
                {a.label}
              </Link>
            ) : (
              <button
                key={a.label}
                ref={(el) => {
                  items.current[i] = el;
                }}
                type="button"
                role="menuitem"
                aria-disabled={a.disabled || undefined}
                className={cls}
                onClick={() => {
                  if (a.disabled) return;
                  setOpen(false);
                  a.onSelect?.();
                }}
              >
                {a.label}
              </button>
            );
          })}
        </div>
      ) : null}
    </div>
  );
}
