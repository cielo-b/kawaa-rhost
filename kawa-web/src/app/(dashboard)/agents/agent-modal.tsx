'use client';

import { Button, LinkButton } from '@/components/ui/button';
import { Banner, Tag } from '@/components/ui/layout';
import { Modal, ModalBody } from '@/components/ui/modal';
import { api } from '@/lib/api';
import { EMPLOYMENT_TYPES, PAYOUT_METHODS, labelFor, type Agent } from '@/lib/models';
import { formatPerKg } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

const day = (iso: string | null | undefined) => (iso ? iso.slice(0, 10) : '—');

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div>
      <h3 className="mb-2 text-xs font-bold tracking-wide text-muted uppercase">{title}</h3>
      {children}
    </div>
  );
}

function Fact({ label, value }: { label: string; value: string | null | undefined }) {
  return (
    <div>
      <dt className="text-sm font-semibold text-muted">{label}</dt>
      <dd className="break-words text-ink">{value || '—'}</dd>
    </div>
  );
}

const FACTS = 'grid gap-3 sm:grid-cols-3';

/**
 * Everything held about one agent, over the list. It shows what the list already has at once, then
 * reads the agent alone, because only that answer carries the past site assignments.
 */
export function AgentModal({
  agent,
  siteNames,
  canEdit,
  onClose,
}: {
  agent: Agent;
  /** Site names by id, as they are now; an assignment's own name is the fallback. */
  siteNames: Map<string, string>;
  canEdit: boolean;
  onClose: () => void;
}) {
  const detail = useResource<Agent | null>(() => api.get<Agent>(`/agents/${agent.id}`), null, [
    agent.id,
  ]);
  const a = detail.value?.id === agent.id ? detail.value : agent;

  return (
    <Modal
      label={`Agent ${a.full_name}`}
      error={detail.error ? errorMessage(detail.error) : ''}
      onClose={onClose}
    >
      <ModalBody title={a.full_name}>
        <div className="flex flex-col gap-5">
          <div className="flex flex-wrap items-center gap-3 text-sm">
            <span className="font-mono text-muted">{a.agent_code}</span>
            <Tag kind={a.status === 'active' ? 'ok' : 'warn'}>{a.status}</Tag>
          </div>

          <Section title="Person">
            <dl className={FACTS}>
              <Fact label="Phone" value={a.phone} />
              <Fact label="Email" value={a.email} />
              <Fact label="Registered" value={day(a.created_at)} />
              <Fact label="Last changed" value={day(a.updated_at)} />
            </dl>
          </Section>

          <Section title="Engagement and payout">
            <dl className={FACTS}>
              <Fact label="Engagement" value={labelFor(EMPLOYMENT_TYPES, a.employment_type)} />
              <Fact
                label="Commission"
                value={
                  Number(a.commission_per_kg) > 0 ? formatPerKg(a.commission_per_kg, 'RWF') : 'None'
                }
              />
              <Fact label="Paid by" value={labelFor(PAYOUT_METHODS, a.payout_method)} />
              <Fact label="Payout account" value={a.payout_account} />
            </dl>
          </Section>

          <Section title="Delivery stations">
            <p className="text-sm text-ink">
              {a.delivery_stations.length === 0
                ? 'None chosen, so they may send coffee to any washing station.'
                : a.delivery_stations.map((s) => s.facility_name).join(', ')}
            </p>
          </Section>

          <Section title="Site assignments">
            {detail.isLoading ? (
              <p className="mb-2 text-sm text-muted" role="status">
                Loading past assignments…
              </p>
            ) : null}
            {a.assignments.length === 0 ? (
              <p className="text-sm text-muted">Not assigned to any site.</p>
            ) : (
              <ul className="flex flex-col gap-1.5 text-sm">
                {a.assignments.map((x) => (
                  <li key={x.id} className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-semibold text-ink">
                      {siteNames.get(x.facility_id) ?? x.facility_name}
                    </span>
                    <span className="text-muted">
                      {day(x.started_at)} → {x.ended_at ? day(x.ended_at) : 'now'}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title="Notes">
            <p className="text-sm whitespace-pre-line text-ink">{a.notes || '—'}</p>
          </Section>

          {a.status === 'active' && a.assignments.every((x) => x.ended_at) ? (
            <Banner kind="warn">No current site, so they cannot record deliveries.</Banner>
          ) : null}

          <div className="flex flex-wrap gap-2">
            <LinkButton href={`/agents/view?id=${a.id}`}>Statistics</LinkButton>
            {canEdit ? (
              <LinkButton href={`/agents/edit?id=${a.id}`} variant="secondary">
                Edit
              </LinkButton>
            ) : null}
            <Button variant="ghost" onPress={onClose}>
              Close
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}
