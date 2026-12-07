import type { ReactNode } from 'react';

/** A white panel with a hairline border; the dashboard's main grouping. */
export function Card({
  children,
  heading,
  padded = true,
}: {
  children: ReactNode;
  heading?: string;
  padded?: boolean;
}) {
  return (
    <section
      className={`rounded-card border border-line bg-white shadow-sm ${padded ? 'p-5' : ''}`}
    >
      {heading ? <h2 className="mb-3 text-base font-bold text-ink">{heading}</h2> : null}
      {children}
    </section>
  );
}

/** Page title, one line of context, and room for actions on the right. */
export function PageHeader({
  title,
  subtitle,
  children,
}: {
  title: string;
  subtitle?: string;
  children?: ReactNode;
}) {
  return (
    <header className="mb-6 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 className="text-2xl font-extrabold tracking-tight text-ink">{title}</h1>
        {subtitle ? <p className="mt-1 max-w-2xl text-sm text-muted">{subtitle}</p> : null}
      </div>
      <div className="flex shrink-0 items-center gap-2">{children}</div>
    </header>
  );
}

export type BannerKind = 'info' | 'warn' | 'danger' | 'ok';

const TONES: Record<BannerKind, string> = {
  info: 'bg-info-soft text-info',
  warn: 'bg-warn-soft text-warn',
  danger: 'bg-danger-soft text-danger',
  ok: 'bg-ok-soft text-ok',
};

/**
 * A message about the page or the last action. Errors use role="alert" so a
 * screen reader announces them as soon as they appear.
 */
export function Banner({ children, kind = 'info' }: { children: ReactNode; kind?: BannerKind }) {
  return (
    <p
      className={`rounded-field px-4 py-3 text-sm font-medium whitespace-pre-line ${TONES[kind]}`}
      role={kind === 'danger' ? 'alert' : 'status'}
    >
      {children}
    </p>
  );
}

/** A small status pill, for things like active / inactive. */
export function Tag({ children, kind = 'info' }: { children: ReactNode; kind?: BannerKind }) {
  return (
    <span className={`inline-block rounded-full px-2.5 py-0.5 text-xs font-bold ${TONES[kind]}`}>
      {children}
    </span>
  );
}

/** What to show where a list would be, when there is nothing in it yet. */
export function Empty({
  title,
  hint,
  children,
}: {
  title: string;
  hint?: string;
  children?: ReactNode;
}) {
  return (
    <div className="rounded-card border border-dashed border-line px-6 py-10 text-center">
      <p className="font-semibold text-ink">{title}</p>
      {hint ? <p className="mx-auto mt-1 max-w-md text-sm text-muted">{hint}</p> : null}
      <div className="mt-4 flex justify-center">{children}</div>
    </div>
  );
}

/** A centred spinner for a page or panel that is still loading. */
export function Loading({ label = 'Loading…' }: { label?: string }) {
  return (
    <div className="flex items-center justify-center gap-3 py-10 text-muted" role="status">
      <span
        className="size-5 animate-spin rounded-full border-2 border-current border-t-transparent"
        aria-hidden="true"
      />
      <span className="text-sm font-medium">{label}</span>
    </div>
  );
}
