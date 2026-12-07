'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { AGENT_MONEY_PERMISSIONS, TopAgentsCard } from '@/components/top-agents-card';
import { Button, LinkButton } from '@/components/ui/button';
import { KpiTile } from '@/components/ui/charts';
import { Banner, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  EMPLOYMENT_TYPES,
  type Agent,
  type EmploymentType,
  type Facility,
  labelFor,
} from '@/lib/models';
import { formatPerKg } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';

import { AgentModal } from './agent-modal';

export default function AgentsPage() {
  return (
    <Guard permissions={['agent.read']}>
      <Agents />
    </Guard>
  );
}

const FIELD =
  'rounded-field border border-line bg-white px-3 py-1.5 text-sm text-ink placeholder:text-muted/60';

/** Where the agent works today: the assignments that have not ended. */
function currentSites(agent: Agent): Agent['assignments'] {
  return agent.assignments.filter((x) => !x.ended_at);
}

/**
 * Field agents: the people who register farmers and buy coffee on the phone.
 * Their site assignments decide which sites their app downloads and where they
 * may record deliveries, so an agent with no current site is called out: they
 * can sign in but cannot record anything.
 */
function Agents() {
  const session = useSession();
  const canManage = session.can('agent.manage');

  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<'' | 'active' | 'inactive'>('');
  const [employment, setEmployment] = useState<EmploymentType | ''>('');
  const [site, setSite] = useState('');
  const [showTop, setShowTop] = useState(false);
  const [viewing, setViewing] = useState<Agent | null>(null);
  const canRank = session.canAny(...AGENT_MONEY_PERMISSIONS);

  const agents = useResource<Agent[]>(() => api.all<Agent>('/agents'), [], []);
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);

  const all = agents.value;
  const sitesById = new Map(facilities.value.map((f) => [f.id, f.name]));
  const unassigned = all.filter((a) => a.status === 'active' && currentSites(a).length === 0);
  const usedSites = [...new Set(all.flatMap((a) => currentSites(a).map((x) => x.facility_id)))];

  const q = search.trim().toLowerCase();
  const shown = all.filter(
    (a) =>
      (!status || a.status === status) &&
      (!employment || a.employment_type === employment) &&
      (!site || currentSites(a).some((x) => x.facility_id === site)) &&
      (!q ||
        [a.full_name, a.agent_code, a.phone ?? '', a.email ?? ''].some((t) =>
          t.toLowerCase().includes(q),
        )),
  );
  const filtering = q !== '' || status !== '' || employment !== '' || site !== '';

  return (
    <>
      <PageHeader
        title="Field agents"
        subtitle="They register farmers and record deliveries in the Kawaa app."
      >
        {canRank && all.length > 0 ? (
          <Button variant="secondary" onPress={() => setShowTop(!showTop)}>
            {showTop ? 'Hide top agents' : 'Show top agents'}
          </Button>
        ) : null}
        {canManage ? <LinkButton href="/agents/new">Add agent</LinkButton> : null}
      </PageHeader>

      {agents.isLoading || facilities.isLoading ? (
        <Loading label="Loading agents…" />
      ) : agents.error ? (
        <Banner kind="danger">{errorMessage(agents.error)}</Banner>
      ) : all.length === 0 ? (
        <Empty
          title="No field agents yet"
          hint="Add an agent and assign them to a site; they can then sign in to the app on their phone."
        >
          {canManage ? <LinkButton href="/agents/new">Add agent</LinkButton> : null}
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <KpiTile label="Agents" value={all.length} />
            <KpiTile label="Active" value={all.filter((a) => a.status === 'active').length} />
            <KpiTile
              label="Working on commission"
              value={all.filter((a) => Number(a.commission_per_kg) > 0).length}
            />
            <KpiTile
              label="Active, no site"
              value={unassigned.length}
              hint="Cannot record deliveries yet"
              tone={unassigned.length > 0 ? 'warn' : 'ink'}
            />
          </div>

          {showTop ? <TopAgentsCard picker /> : null}

          <div className="flex flex-wrap items-center gap-3">
            <label className="min-w-56 flex-1">
              <span className="sr-only">Search agents</span>
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search name, code, phone, email…"
                className={`${FIELD} w-full`}
              />
            </label>
            <label>
              <span className="sr-only">Status</span>
              <select
                value={status}
                onChange={(e) => setStatus(e.target.value as '' | 'active' | 'inactive')}
                className={`${FIELD} font-semibold`}
              >
                <option value="">Any status</option>
                <option value="active">Active</option>
                <option value="inactive">Inactive</option>
              </select>
            </label>
            <label>
              <span className="sr-only">Engagement</span>
              <select
                value={employment}
                onChange={(e) => setEmployment(e.target.value as EmploymentType | '')}
                className={`${FIELD} font-semibold`}
              >
                <option value="">Any engagement</option>
                {EMPLOYMENT_TYPES.map((t) => (
                  <option key={t.value} value={t.value}>
                    {t.label}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <span className="sr-only">Site</span>
              <select
                value={site}
                onChange={(e) => setSite(e.target.value)}
                className={`${FIELD} font-semibold`}
              >
                <option value="">Any site</option>
                {usedSites.map((id) => (
                  <option key={id} value={id}>
                    {sitesById.get(id) ?? 'Unknown site'}
                  </option>
                ))}
              </select>
            </label>
            {filtering ? (
              <button
                type="button"
                onClick={() => {
                  setSearch('');
                  setStatus('');
                  setEmployment('');
                  setSite('');
                }}
                className="text-sm font-semibold text-brand-dark underline"
              >
                Clear filters
              </button>
            ) : null}
            <span className="text-sm text-muted" role="status">
              {shown.length} of {all.length}
            </span>
          </div>

          {shown.length === 0 ? (
            <Empty title="No agent matches" hint="Try a different search or clear the filters." />
          ) : (
            <Table caption="Field agents">
              <thead>
                <tr>
                  {['Name', 'Code', 'Phone', 'Works at', 'Engagement'].map((h) => (
                    <th key={h} scope="col" className={TH}>
                      {h}
                    </th>
                  ))}
                  <th scope="col" className={`${TH} text-right`}>
                    Commission
                  </th>
                  <th scope="col" className={TH}>
                    Status
                  </th>
                  <th scope="col" className={TH}>
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((a) => {
                  const sites = currentSites(a);
                  const active = a.status === 'active';
                  return (
                    <tr key={a.id} className="hover:bg-brand-soft/40">
                      <th scope="row" className={`${TD} font-semibold`}>
                        <button
                          type="button"
                          aria-haspopup="dialog"
                          onClick={() => setViewing(a)}
                          className="text-left font-semibold text-ink underline decoration-line hover:decoration-brand"
                        >
                          {a.full_name}
                        </button>
                      </th>
                      <td className={`${TD} font-mono text-xs text-muted`}>{a.agent_code}</td>
                      <td className={`${TD} whitespace-nowrap text-muted`}>{a.phone || '—'}</td>
                      <td className={TD}>
                        {sites.length === 0 ? (
                          <span className={active ? 'font-semibold text-warn' : 'text-muted'}>
                            No site assigned
                          </span>
                        ) : (
                          sites
                            .map((x) => sitesById.get(x.facility_id) ?? x.facility_name)
                            .join(', ')
                        )}
                      </td>
                      <td className={TD}>{labelFor(EMPLOYMENT_TYPES, a.employment_type)}</td>
                      <td className={`${TD} text-right whitespace-nowrap`}>
                        {Number(a.commission_per_kg) > 0
                          ? formatPerKg(a.commission_per_kg, 'RWF')
                          : 'None'}
                      </td>
                      <td className={TD}>
                        <Tag kind={active ? 'ok' : 'warn'}>{a.status}</Tag>
                      </td>
                      <td className={`${TD} whitespace-nowrap`}>
                        <div className="flex justify-end gap-2">
                          <Button variant="ghost" size="sm" onPress={() => setViewing(a)}>
                            View<span className="sr-only"> {a.full_name}</span>
                          </Button>
                          {canManage ? (
                            <LinkButton href={`/agents/edit?id=${a.id}`} variant="ghost" size="sm">
                              Edit<span className="sr-only"> {a.full_name}</span>
                            </LinkButton>
                          ) : null}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          )}
        </div>
      )}

      {viewing ? (
        <AgentModal
          agent={viewing}
          siteNames={sitesById}
          canEdit={canManage}
          onClose={() => setViewing(null)}
        />
      ) : null}
    </>
  );
}
