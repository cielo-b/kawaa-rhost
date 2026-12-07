'use client';

import { useState } from 'react';

import { FloatForm } from '../agent-cash/float-form';

import { Banner, Loading } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { FLOAT_KINDS, labelFor, type AgentMoney, type FloatKind } from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSeasonChoice } from '@/lib/use-season';

const SELECT_CLASS = 'rounded-field border border-line bg-white px-3 py-2.5 text-[15px] text-ink';

/**
 * Cash handed to an agent to buy with, or handed back, from the cash book.
 *
 * Cash given to an agent is not a free-standing cash-out: the Agent money screen works out how much
 * each agent should be holding from exactly these records, so the cash book does not post it by hand.
 * It opens the same form as the Agent money page and saves through the same API, so the books and the
 * agent's own figures cannot disagree, and the movement then shows on the cash book statement.
 *
 * Render it inside a `Modal`: its form is a card that the dialog flattens.
 */
export function GiveCash({
  onClose,
  onDone,
}: {
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;
  const [agentId, setAgentId] = useState('');
  const [kind, setKind] = useState<FloatKind>('issued');

  const positions = useResource<AgentMoney[]>(
    () =>
      seasonId
        ? api.items<AgentMoney>('/agent-cash', { session_id: seasonId })
        : Promise.resolve([]),
    [],
    [seasonId],
  );
  const agents = [...positions.value].sort((a, b) => a.full_name.localeCompare(b.full_name));
  const agent = agents.find((a) => a.agent_id === agentId) ?? agents[0] ?? null;

  if (seasons.isLoading || positions.isLoading) {
    return (
      <section className="p-5">
        <Loading label="Loading agents…" />
      </section>
    );
  }
  if (seasons.error || positions.error) {
    return (
      <section className="p-5">
        <Banner kind="danger">{errorMessage(seasons.error ?? positions.error)}</Banner>
      </section>
    );
  }
  if (!seasons.selected || !agent) {
    return (
      <section className="p-5">
        <Banner kind="warn">
          There is no field agent assigned to a site in an open season, so there is nobody to give
          cash to yet.
        </Banner>
      </section>
    );
  }

  return (
    <>
      <section className="flex flex-col gap-4 p-5 pb-0">
        <h2 className="text-base font-bold text-ink">Cash for an agent</h2>
        <div className="grid gap-4 sm:grid-cols-2">
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            Agent
            <Select
              value={agent.agent_id}
              className={`${SELECT_CLASS} w-full`}
              onChange={setAgentId}
              options={agents.map((a) => ({
                value: a.agent_id,
                label: `${a.full_name} · holding ${formatPrice(a.float_in_hand, a.currency)}`,
                hint: a.agent_code,
              }))}
            />
          </label>
          <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
            What happened
            <select
              value={kind}
              className={SELECT_CLASS}
              onChange={(e) => setKind(e.target.value as FloatKind)}
            >
              <option value="issued">Give cash to the agent</option>
              <option value="returned">Take cash back from the agent</option>
            </select>
          </label>
        </div>
        <p className="text-sm text-muted">
          {labelFor(FLOAT_KINDS, kind)} for the {seasons.selected.name} season.
        </p>
      </section>
      <FloatForm
        key={`${agent.agent_id}-${kind}`}
        agent={agent}
        kind={kind}
        onClose={onClose}
        onSaved={onDone}
      />
    </>
  );
}
