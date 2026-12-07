import { useId, type ReactNode } from 'react';

/** A titled part of the report. */
export function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="flex flex-col gap-3">
      <h2 id={id} className="text-base font-bold text-ink">
        {title}
      </h2>
      {children}
    </section>
  );
}
