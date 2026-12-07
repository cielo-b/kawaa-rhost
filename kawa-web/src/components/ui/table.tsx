import type { ReactNode } from 'react';

/**
 * The frame for a data table: a rounded panel that scrolls sideways on a narrow
 * screen. Pages supply their own <thead> and rows, so columns stay typed and
 * readable instead of going through a column-definition abstraction.
 *
 * Use `th scope="col"` in the header and `th scope="row"` on the first cell of
 * each row, so a screen reader can name the cells it reads out.
 */
export function Table({ children, caption }: { children: ReactNode; caption?: string }) {
  return (
    <div className="overflow-x-auto rounded-card border border-line bg-white print:overflow-visible print:text-xs">
      <table className="w-full border-collapse text-left text-sm">
        {/* Describes the table for screen readers; not shown on screen. */}
        {caption ? <caption className="sr-only">{caption}</caption> : null}
        {children}
      </table>
    </div>
  );
}

/** Shared cell classes, so every table lines up the same way. */
export const TH =
  'border-b border-line px-4 py-2.5 text-xs font-bold tracking-wide text-muted uppercase';
export const TD = 'border-b border-line/60 px-4 py-3 align-middle';
