'use client';

import { TopAgents } from '@/components/top-agents';
import { LinkButton } from '@/components/ui/button';
import { Banner, Card, Empty, Loading } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { api } from '@/lib/api';
import { topAgents } from '@/lib/agent-ranking';
import type { AgentMoney } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { useSeasonChoice } from '@/lib/use-season';

/** Who may see the agents' money, which is where the ranking comes from (the API's own rule). */
export const AGENT_MONEY_PERMISSIONS = [
  'cash.count',
  'cash.float.issue',
  'payment.create',
  'cash.reimburse.approve',
];

/**
 * The best agents of a season, by coffee weighed at the station. Loads the season's cash positions
 * (one request for every agent) and ranks them. With `picker` the viewer can change the season;
 * without, it shows the current one. Renders nothing for someone who may not see agent money.
 */
export function TopAgentsCard({ picker = false, keep = 5 }: { picker?: boolean; keep?: number }) {
  const session = useSession();
  const allowed = session.canAny(...AGENT_MONEY_PERMISSIONS);
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;

  const positions = useResource<AgentMoney[]>(
    () =>
      allowed && seasonId
        ? api.items<AgentMoney>('/agent-cash', { session_id: seasonId })
        : Promise.resolve([]),
    [],
    [allowed, seasonId],
  );

  if (!allowed) return null;
  const ranked = topAgents(positions.value, keep);

  return (
    <Card heading="Top agents">
      {picker && seasons.seasons.length > 0 ? (
        <div className="mb-4">
          <SeasonPicker seasons={seasons.seasons} selectedId={seasonId} onSelect={seasons.select} />
        </div>
      ) : seasons.selected ? (
        <p className="mb-3 text-sm text-muted">{seasons.selected.name}</p>
      ) : null}

      {seasons.error || positions.error ? (
        <Banner kind="danger">{errorMessage(seasons.error ?? positions.error)}</Banner>
      ) : seasons.isLoading || positions.isLoading ? (
        <Loading />
      ) : ranked.length === 0 ? (
        <Empty
          title="No coffee weighed yet"
          hint="Agents appear once a load they sent is weighed."
        />
      ) : (
        <div className="flex flex-col gap-4">
          <TopAgents agents={ranked} linkable={session.can('agent.read')} />
          <p className="text-xs text-muted">
            Ranked by coffee weighed at the washing station on loads each agent sent. This is volume
            only, not quality.
          </p>
          {!picker ? (
            <div>
              <LinkButton href="/agents" variant="secondary" size="sm">
                All agents
              </LinkButton>
            </div>
          ) : null}
        </div>
      )}
    </Card>
  );
}
