'use client';

import { Guard } from '@/components/guards';
import { LinkButton } from '@/components/ui/button';
import { Banner, Loading, PageHeader } from '@/components/ui/layout';
import { api } from '@/lib/api';
import type { Agent, Facility } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useQueryParam } from '@/lib/query-param';
import { useResource } from '@/lib/resource';

import { AgentForm } from './agent-form';

export default function AgentEditPage() {
  return (
    <Guard permissions={['agent.manage']}>
      <AgentEdit />
    </Guard>
  );
}

function AgentEdit() {
  const id = useQueryParam('id');
  const agent = useResource<Agent | null>(
    () => (id ? api.get<Agent>(`/agents/${id}`) : Promise.resolve(null)),
    null,
    [id],
  );
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  if (!id) {
    return (
      <>
        <PageHeader title="Edit agent" />
        <Banner kind="warn">No agent was chosen.</Banner>
        <div className="mt-4">
          <LinkButton href="/agents" variant="ghost">
            Back to agents
          </LinkButton>
        </div>
      </>
    );
  }
  if (agent.error) return <Banner kind="danger">{errorMessage(agent.error)}</Banner>;
  if (facilities.error) return <Banner kind="danger">{errorMessage(facilities.error)}</Banner>;
  // The form reads the agent once, on its first render, so it is mounted only when both are here.
  if (!agent.value || agent.value.id !== id || facilities.isLoading) {
    return <Loading label="Loading agent…" />;
  }
  return <AgentForm key={agent.value.id} agent={agent.value} facilities={facilities.value} />;
}
