import { describe, expect, it } from 'vitest';

import { topAgents } from './agent-ranking';
import type { AgentMoney } from './models';

const m = (agent_id: string, full_name: string, station_kg: string, station_loads = 1) =>
  ({ agent_id, full_name, agent_code: agent_id, station_kg, station_loads }) as AgentMoney;

describe('topAgents', () => {
  it('ranks by kilos weighed and leaves out agents with none', () => {
    const top = topAgents([m('a', 'Ann', '100'), m('b', 'Bo', '250'), m('c', 'Cy', '0')]);
    expect(top.map((t) => t.name)).toEqual(['Bo', 'Ann']);
  });
  it('keeps only the number asked for', () => {
    const many = Array.from({ length: 9 }, (_, i) => m(String(i), `A${i}`, String(i + 1)));
    expect(topAgents(many, 3)).toHaveLength(3);
  });
  it('breaks ties by name', () => {
    expect(topAgents([m('b', 'Bo', '5'), m('a', 'Ann', '5')]).map((t) => t.name)).toEqual([
      'Ann',
      'Bo',
    ]);
  });
});
