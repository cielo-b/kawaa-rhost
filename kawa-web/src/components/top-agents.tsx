import Link from 'next/link';

import type { RankedAgent } from '@/lib/agent-ranking';

const MEDAL = ['bg-warn text-white', 'bg-muted text-white', 'bg-accent text-white'] as const;

/**
 * The agents who brought in the most coffee, best first, each with a bar scaled to the leader.
 * Presentational: the page ranks and fetches. Names link to the agent's page only where the
 * viewer may open it (`linkable`).
 */
export function TopAgents({ agents, linkable }: { agents: RankedAgent[]; linkable: boolean }) {
  const max = Math.max(1, ...agents.map((a) => a.kg));
  return (
    <ol aria-label="Agents ranked by coffee weighed at the station" className="flex flex-col gap-3">
      {agents.map((a, i) => (
        <li key={a.agentId} className="flex items-center gap-3">
          <span
            aria-hidden="true"
            className={`flex size-7 shrink-0 items-center justify-center rounded-full text-xs font-bold ${
              MEDAL[i] ?? 'bg-brand-soft text-brand-dark'
            }`}
          >
            {i + 1}
          </span>
          <div className="min-w-0 flex-1 text-sm">
            <div className="mb-1 flex items-baseline justify-between gap-3">
              <span className="truncate font-semibold text-ink">
                <span className="sr-only">{`Number ${i + 1}: `}</span>
                {linkable ? (
                  <Link href={`/agents/view?id=${a.agentId}`} className="hover:underline">
                    {a.name}
                  </Link>
                ) : (
                  a.name
                )}
              </span>
              <span className="shrink-0 font-semibold text-ink">
                {Math.round(a.kg).toLocaleString('en')} kg
                <span className="ml-1.5 font-normal text-muted">
                  · {a.loads} {a.loads === 1 ? 'load' : 'loads'}
                </span>
              </span>
            </div>
            <div className="h-2 rounded-full bg-brand-soft" aria-hidden="true">
              <div
                className="h-full rounded-full bg-brand"
                style={{ width: `${Math.max(3, (a.kg / max) * 100)}%` }}
              />
            </div>
          </div>
        </li>
      ))}
    </ol>
  );
}
