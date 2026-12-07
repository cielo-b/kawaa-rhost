import Link from 'next/link';
import type { ReactNode } from 'react';

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
export type ButtonSize = 'sm' | 'md';

const BASE =
  'inline-flex items-center justify-center gap-2 rounded-field border font-semibold no-underline transition-colors';

const VARIANTS: Record<ButtonVariant, string> = {
  primary: 'bg-brand text-white hover:bg-brand-dark border-transparent',
  secondary: 'bg-brand-soft text-brand-dark hover:bg-line border-transparent',
  ghost: 'bg-white text-brand-dark hover:bg-brand-soft border-line',
  danger: 'bg-danger text-white hover:brightness-90 border-transparent',
};

const SIZES: Record<ButtonSize, string> = {
  sm: 'px-3 py-1.5 text-sm',
  md: 'px-4 py-2.5 text-[15px]',
};

function look(variant: ButtonVariant, size: ButtonSize, block: boolean): string {
  return [BASE, VARIANTS[variant], SIZES[size], block ? 'w-full' : ''].join(' ');
}

export interface ButtonProps {
  children: ReactNode;
  variant?: ButtonVariant;
  size?: ButtonSize;
  type?: 'button' | 'submit' | 'reset';
  disabled?: boolean;
  /** Shows a spinner and blocks further presses while an action runs. */
  busy?: boolean;
  block?: boolean;
  onPress?: () => void;
}

/**
 * A button that does something on this page.
 *
 * To go somewhere, use `LinkButton`: a `<button>` inside an `<a>` is invalid
 * HTML, and the browser runs the button's activation instead of following the
 * link, so such a button looks enabled and does nothing.
 */
export function Button({
  children,
  variant = 'primary',
  size = 'md',
  type = 'button',
  disabled = false,
  busy = false,
  block = false,
  onPress,
}: ButtonProps) {
  return (
    <button
      type={type}
      disabled={disabled || busy}
      aria-busy={busy ? true : undefined}
      onClick={onPress}
      className={`${look(variant, size, block)} disabled:cursor-not-allowed disabled:opacity-50`}
    >
      {busy ? (
        <span
          className="size-4 animate-spin rounded-full border-2 border-current border-t-transparent"
          aria-hidden="true"
        />
      ) : null}
      {children}
    </button>
  );
}

export interface LinkButtonProps {
  children: ReactNode;
  /** Where it goes. */
  href: string;
  variant?: ButtonVariant;
  size?: ButtonSize;
  block?: boolean;
}

/**
 * A link that looks like a button, for anything that navigates. Being a real
 * anchor, it keeps middle-click, Cmd-click and "open in new tab" working, and a
 * screen reader announces it as a link rather than a button.
 */
export function LinkButton({
  children,
  href,
  variant = 'primary',
  size = 'md',
  block = false,
}: LinkButtonProps) {
  return (
    <Link href={href} className={look(variant, size, block)}>
      {children}
    </Link>
  );
}
