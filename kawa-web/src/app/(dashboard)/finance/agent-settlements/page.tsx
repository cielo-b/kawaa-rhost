'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { Modal, ModalBody } from '@/components/ui/modal';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { TD, TH, Table } from '@/components/ui/table';
import { settlementTone } from '@/lib/agent-money';
import { api } from '@/lib/api';
import { required, useForm } from '@/lib/form';
import {
  PAYOUT_METHODS,
  SETTLEMENT_ITEM_KINDS,
  SETTLEMENT_STATUSES,
  labelFor,
  type AgentSettlement,
} from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { CallApprovers } from '@/components/call-approvers';
import { useSession } from '@/lib/session';
import { useSeasonChoice } from '@/lib/use-season';

export default function AgentSettlementsPage() {
  return (
    <Guard permissions={['agent.read', 'payment.create', 'cash.reimburse.approve']}>
      <AgentSettlements />
    </Guard>
  );
}

/**
 * Statements: what the cooperative owes each agent, and how far along paying it
 * has got.
 *
 * Each one is drawn up on the agent money page, approved here by somebody other
 * than the person who drew it up, and then marked paid. Refusing one is not a
 * deletion: everything it covered goes back to being outstanding, so the money
 * is never lost, it is only unclaimed again.
 */
function AgentSettlements() {
  const user = useSession();
  const seasons = useSeasonChoice();
  const seasonId = seasons.selected?.id ?? null;
  const [status, setStatus] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  const [failure, setFailure] = useState('');

  const statements = useResource<AgentSettlement[]>(
    () =>
      seasonId
        ? api.all<AgentSettlement>('/agent-settlements', {
            session_id: seasonId,
            ...(status ? { status } : {}),
          })
        : Promise.resolve([]),
    [],
    [seasonId, status],
  );

  const canApprove = user.can('cash.reimburse.approve');
  const canPay = user.can('payment.execute');
  const waiting = statements.value.filter((s) => s.status === 'pending_approval').length;

  return (
    <>
      <PageHeader
        title="Agent statements"
        subtitle="Money the cooperative owes its agents: what they spent out of their own pocket, and the commission they earned."
      >
        <LinkButton href="/finance/agent-cash" variant="secondary">
          Agent money
        </LinkButton>
      </PageHeader>

      {seasons.isLoading ? (
        <Loading label="Loading seasons…" />
      ) : seasons.error ? (
        <Banner kind="danger">{errorMessage(seasons.error)}</Banner>
      ) : !seasons.selected ? (
        <Empty title="No season" hint="Statements belong to a buying season.">
          <LinkButton href="/seasons" variant="secondary">
            Seasons
          </LinkButton>
        </Empty>
      ) : (
        <div className="flex flex-col gap-5">
          <Card>
            <div className="flex flex-wrap items-center gap-4">
              <SeasonPicker
                seasons={seasons.seasons}
                selectedId={seasonId}
                onSelect={seasons.select}
              />
              <label className="flex items-center gap-2 text-sm">
                <span className="font-semibold text-ink">Showing</span>
                <select
                  value={status}
                  onChange={(e) => setStatus(e.target.value)}
                  className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
                >
                  <option value="">All statements</option>
                  {SETTLEMENT_STATUSES.map((s) => (
                    <option key={s.value} value={s.value}>
                      {s.label}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          </Card>

          {waiting > 0 && canApprove ? (
            <Banner kind="warn">
              {waiting === 1
                ? 'One statement is waiting for your approval.'
                : `${waiting} statements are waiting for your approval.`}
            </Banner>
          ) : null}
          {failure ? <Banner kind="danger">{failure}</Banner> : null}

          {statements.isLoading ? (
            <Loading label="Loading statements…" />
          ) : statements.error ? (
            <Banner kind="danger">{errorMessage(statements.error)}</Banner>
          ) : statements.value.length === 0 ? (
            <Empty
              title="No statements"
              hint="Draw one up from the agent money page once an agent has spent their own money or earned commission."
            >
              <LinkButton href="/finance/agent-cash" variant="secondary">
                Agent money
              </LinkButton>
            </Empty>
          ) : (
            <Card padded={false}>
              <Table caption="Agent statements">
                <thead>
                  <tr>
                    <th scope="col" className={TH}>
                      Agent
                    </th>
                    <th scope="col" className={TH}>
                      Their own money
                    </th>
                    <th scope="col" className={TH}>
                      Commission
                    </th>
                    <th scope="col" className={TH}>
                      Total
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
                  {statements.value.map((st) => (
                    <tr key={st.id}>
                      <th scope="row" className={`${TD} font-semibold text-ink`}>
                        {st.full_name}
                        <span className="block font-mono text-xs font-normal text-muted">
                          {st.agent_code} · {new Date(st.created_at).toLocaleDateString()}
                        </span>
                      </th>
                      <td className={TD}>{formatPrice(st.own_money_amount, st.currency)}</td>
                      <td className={TD}>{formatPrice(st.commission_amount, st.currency)}</td>
                      <td className={`${TD} font-semibold text-ink`}>
                        {formatPrice(st.total_amount, st.currency)}
                      </td>
                      <td className={TD}>
                        <Tag kind={settlementTone(st.status)}>
                          {labelFor(SETTLEMENT_STATUSES, st.status)}
                        </Tag>
                        {st.paid_at ? (
                          <span className="block text-xs text-muted">
                            {labelFor(PAYOUT_METHODS, st.payout_method ?? 'cash')}
                            {st.payout_reference ? ` · ${st.payout_reference}` : ''}
                          </span>
                        ) : null}
                        {st.status === 'rejected' && st.decision_reason ? (
                          <span className="block text-xs text-muted">{st.decision_reason}</span>
                        ) : null}
                      </td>
                      <td className={`${TD} whitespace-nowrap`}>
                        <Button
                          variant="ghost"
                          onPress={() => setOpen(open === st.id ? null : st.id)}
                        >
                          {open === st.id ? 'Hide' : 'Open'}
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            </Card>
          )}

          {open ? (
            <Statement
              id={open}
              canApprove={canApprove}
              canPay={canPay}
              onChanged={() => {
                statements.reload();
                setFailure('');
              }}
              onFailure={setFailure}
              failure={failure}
            />
          ) : null}
        </div>
      )}
    </>
  );
}

/**
 * One statement, with every record it covers and the decisions open on it.
 *
 * The lines matter to both sides: the agent can check the receipts against what
 * they remember buying, and the office can see that a delivery is paid for once
 * and only once.
 */
function Statement({
  id,
  canApprove,
  canPay,
  onChanged,
  onFailure,
  failure,
}: {
  id: string;
  canApprove: boolean;
  canPay: boolean;
  onChanged: () => void;
  onFailure: (message: string) => void;
  /** The last failure, shown inside the dialog while it is open. */
  failure: string;
}) {
  const session = useSession();
  const [asking, setAsking] = useState<'approve' | 'reject' | null>(null);
  const [busy, setBusy] = useState(false);
  const [paying, setPaying] = useState(false);
  const closePaying = () => {
    setPaying(false);
    onFailure('');
  };

  const statement = useResource<AgentSettlement | null>(
    () => api.get<AgentSettlement>(`/agent-settlements/${id}`),
    null,
    [id],
  );
  const st = statement.value;

  const decide = async (what: 'approve' | 'reject', reason: string) => {
    if (!st) return;
    setBusy(true);
    onFailure('');
    try {
      await api.post(`/agent-settlements/${st.id}/${what}`, reason ? { reason } : {});
      setAsking(null);
      statement.reload();
      onChanged();
    } catch (e) {
      onFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  if (statement.isLoading && !st) return <Loading label="Loading the statement…" />;
  if (statement.error) return <Banner kind="danger">{errorMessage(statement.error)}</Banner>;
  if (!st) return null;

  const waiting = st.status === 'pending_approval';
  const userId = session.user?.id ?? null;

  return (
    <Card heading={`${st.full_name} · ${formatPrice(st.total_amount, st.currency)}`}>
      <div className="flex flex-col gap-4">
        {st.note ? <p className="text-sm text-muted">{st.note}</p> : null}

        <Table caption="What this statement pays for">
          <thead>
            <tr>
              <th scope="col" className={TH}>
                For
              </th>
              <th scope="col" className={TH}>
                Receipt
              </th>
              <th scope="col" className={TH}>
                Amount
              </th>
            </tr>
          </thead>
          <tbody>
            {st.items.map((item) => (
              <tr key={`${item.kind}-${item.source_id}`}>
                <td className={TD}>{labelFor(SETTLEMENT_ITEM_KINDS, item.kind)}</td>
                <td className={`${TD} font-mono text-xs text-muted`}>{item.reference ?? '—'}</td>
                <td className={TD}>{formatPrice(item.amount, st.currency)}</td>
              </tr>
            ))}
          </tbody>
        </Table>

        {waiting ? (
          <p>
            <CallApprovers people={st.approvers} userId={userId} />
          </p>
        ) : null}

        {asking === 'approve' ? (
          <Confirm
            title={`Approve ${formatPrice(st.total_amount, st.currency)} for ${st.full_name}?`}
            detail="It can then be paid. The API refuses an approval by whoever drew the statement up."
            confirmLabel="Approve"
            busy={busy}
            onConfirm={(reason) => decide('approve', reason)}
            onCancel={() => setAsking(null)}
          />
        ) : asking === 'reject' ? (
          <Confirm
            title={`Refuse this statement?`}
            detail="Everything it covers goes back to being outstanding, so it can be drawn up again."
            confirmLabel="Refuse"
            reasonLabel="Why (the agent and the accountant see this)"
            danger
            busy={busy}
            onConfirm={(reason) => decide('reject', reason)}
            onCancel={() => setAsking(null)}
          />
        ) : (
          <div className="flex flex-wrap gap-2">
            {waiting && canApprove ? (
              <>
                <Button onPress={() => setAsking('approve')}>Approve</Button>
                <Button variant="ghost" onPress={() => setAsking('reject')}>
                  Refuse
                </Button>
              </>
            ) : null}
            {waiting && !canApprove ? (
              <p className="text-sm text-muted">
                Approving a statement needs the cash.reimburse.approve permission, which you do not
                hold.
              </p>
            ) : null}
            {st.status === 'approved' && canPay ? (
              <Button
                onPress={() => {
                  onFailure('');
                  setPaying(true);
                }}
              >
                Mark as paid
              </Button>
            ) : null}
            {st.status === 'approved' && !canPay ? (
              <p className="text-sm text-muted">
                Approved. Paying it out needs the payment.execute permission.
              </p>
            ) : null}
          </div>
        )}

        {paying ? (
          <Modal label="Record the payment" size="md" error={failure} onClose={closePaying}>
            <ModalBody title={`Pay ${st.full_name}`}>
              <PayForm
                statement={st}
                onClose={closePaying}
                onPaid={() => {
                  setPaying(false);
                  statement.reload();
                  onChanged();
                }}
                onFailure={onFailure}
              />
            </ModalBody>
          </Modal>
        ) : null}
      </div>
    </Card>
  );
}

/** How the money reached the agent, so the payment can be traced afterwards. */
function PayForm({
  statement,
  onClose,
  onPaid,
  onFailure,
}: {
  statement: AgentSettlement;
  onClose: () => void;
  onPaid: () => void;
  onFailure: (message: string) => void;
}) {
  const form = useForm({
    initial: { method: 'cash', reference: '', note: '' },
    rules: { method: [required('How was it paid?')] },
    onSubmit: async (v) => {
      onFailure('');
      try {
        await api.post(`/agent-settlements/${statement.id}/pay`, {
          method: v.method,
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
          ...(v.note.trim() ? { note: v.note.trim() } : {}),
        });
        onPaid();
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <form onSubmit={form.submit} className="flex max-w-xl flex-col gap-4" noValidate>
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField field={form.field('method')} label="Paid by" options={PAYOUT_METHODS} />
        <TextField
          field={form.field('reference')}
          label="Reference"
          hint="Mobile money transaction, cheque or voucher number."
        />
        <TextField field={form.field('note')} label="Note" />
      </div>
      <div className="flex gap-2">
        <Button type="submit" busy={form.submitting}>
          Record {formatPrice(statement.total_amount, statement.currency)} paid
        </Button>
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
