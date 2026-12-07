/**
 * Who bought the most, ranked from the agents' season cash positions.
 *
 * The measure is the coffee weighed at the washing station on loads the agent
 * sent (`station_kg`), not what the phone recorded: it is what actually
 * arrived, so it cannot be flattered. Volume is all it says; it is not a
 * judgement of quality.
 */
import type { AgentMoney } from './models';

export interface RankedAgent {
  agentId: string;
  name: string;
  code: string;
  kg: number;
  loads: number;
}

export function topAgents(positions: AgentMoney[], keep = 5): RankedAgent[] {
  return positions
    .map((m) => ({
      agentId: m.agent_id,
      name: m.full_name,
      code: m.agent_code,
      kg: Number(m.station_kg),
      loads: m.station_loads,
    }))
    .filter((a) => Number.isFinite(a.kg) && a.kg > 0)
    .sort((a, b) => b.kg - a.kg || a.name.localeCompare(b.name))
    .slice(0, keep);
}
