import type { ReactNode } from 'react';

const HIGHLIGHTS = [
  {
    title: 'From farm to mill',
    text: 'Follow coffee through collection, dispatch and processing.',
  },
  {
    title: 'Clear books',
    text: 'See cash, payments and cooperative accounts in one place.',
  },
  {
    title: 'Works with the field app',
    text: 'Agents record on their phones, even without a network.',
  },
];

/** The Kawaa mark, the same bean as the browser tab icon. */
function Mark({ className, groove = 'stroke-brand' }: { className: string; groove?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 64 64" className={className}>
      <g transform="rotate(-35 32 32)">
        <ellipse cx="32" cy="32" rx="14" ry="20" fill="currentColor" />
        <path
          d="M32 12C22 24 42 40 32 52"
          fill="none"
          className={groove}
          strokeWidth="3.5"
          strokeLinecap="round"
        />
      </g>
    </svg>
  );
}

function Brand() {
  return (
    <div className="flex items-center gap-3">
      <span className="flex size-11 items-center justify-center rounded-card bg-brand ring-1 ring-white/20">
        <Mark className="size-9 text-white" />
      </span>
      <span className="text-2xl font-extrabold tracking-tight">Kawaa</span>
    </div>
  );
}

/**
 * The frame around signing in: what Kawaa is on one side, the step in hand on the other. On a narrow
 * screen the side panel goes and the brand sits above the form.
 */
export function AuthShell({ children, footer }: { children: ReactNode; footer: ReactNode }) {
  return (
    <div className="grid min-h-dvh lg:grid-cols-[1.1fr_1fr]">
      <aside
        aria-label="About Kawaa"
        className="relative hidden flex-col justify-between gap-10 overflow-hidden bg-brand-dark p-12 text-white lg:flex xl:p-16"
      >
        <Mark
          className="pointer-events-none absolute -right-40 -bottom-48 size-[32rem] text-white/5"
          groove="stroke-brand-dark"
        />
        <Brand />
        <div className="relative max-w-md">
          <p className="text-4xl leading-tight font-extrabold tracking-tight text-balance xl:text-5xl">
            Every bean accounted for.
          </p>
          <p className="mt-4 text-lg text-white/80">
            The dashboard for coffee cooperatives and their supply chain.
          </p>
          <ul className="mt-10 flex flex-col gap-5">
            {HIGHLIGHTS.map((h) => (
              <li key={h.title} className="flex gap-4">
                <span className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-full bg-white/15">
                  <svg
                    aria-hidden="true"
                    viewBox="0 0 24 24"
                    className="size-4"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="3"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  >
                    <path d="m5 12.5 4.5 4.5L19 7.5" />
                  </svg>
                </span>
                <div>
                  <p className="font-semibold">{h.title}</p>
                  <p className="text-sm text-white/75">{h.text}</p>
                </div>
              </li>
            ))}
          </ul>
        </div>
        <p className="relative text-sm text-white/70">Coffee supply chain platform</p>
      </aside>

      <main className="flex flex-col items-center justify-center bg-brand-soft/40 px-4 py-10 sm:px-8">
        <div className="w-full max-w-md">
          <div className="mb-8 flex justify-center text-brand-dark lg:hidden">
            <Brand />
          </div>
          <div className="rounded-card shadow-xl shadow-brand-dark/10">{children}</div>
          <div className="mt-6 text-center text-sm text-muted">{footer}</div>
        </div>
      </main>
    </div>
  );
}
