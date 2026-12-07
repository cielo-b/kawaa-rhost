'use client';

import { useState } from 'react';

import { Attachments } from '@/components/attachments';
import { Guard } from '@/components/guards';
import { SlipPicker } from '@/components/ui/slip-picker';
import { Button } from '@/components/ui/button';
import { Confirm } from '@/components/ui/confirm';
import { TextField } from '@/components/ui/fields';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { SeasonPicker } from '@/components/ui/season-picker';
import { Tabs } from '@/components/ui/tabs';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { progressText, voteDone } from '@/lib/approvals';
import { runActions, runTone, ratesFrom, ratesProblem } from '@/lib/farmer-runs';
import { required, useForm } from '@/lib/form';
import {
  FARMER_PAY_METHODS,
  FARMER_RUN_KINDS,
  FARMER_RUN_STATUSES,
  labelFor,
  type FarmerOwed,
  type FarmerPaymentRun,
  type Grade,
} from '@/lib/models';
import { formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { CallApprovers } from '@/components/call-approvers';
import { useSession } from '@/lib/session';
import { sendSlip } from '@/lib/slip-upload';
import { canAttachTo } from '@/lib/attachments';
import { useSeasonChoice } from '@/lib/use-season';

export default function FarmerPaymentsPage() {
  return (
    <Guard
      orgWide
      permissions={[
        'payment.create',
        'payment.approve',
        'payment.execute',
        'second_payment.approve',
      ]}
    >
      <FarmerPayments />
    </Guard>
  );
}

type Deciding = { id: string; what: 'approve' | 'reject' | 'cancel' | 'pay' };

/**
 * The cooperative paying its farmers, in runs.
 *
 * The accountant draws a run up, somebody else approves it, and the accountant pays it out. An owed
 * run pays what is still owed on coffee already bought. A second payment tops that coffee up by
 * kilos times a rate per grade that the cooperative decides, once at the end of a season or batch by
 * batch; the same coffee is never topped up twice. Drawing a run up reserves what it covers, and a
 * cancelled or rejected one frees it again.
 */
function FarmerPayments() {
  const user = useSession();
  const seasons = useSeasonChoice();
  const [failure, setFailure] = useState('');
  const [done, setDone] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  const [deciding, setDeciding] = useState<Deciding | null>(null);
  const [busy, setBusy] = useState(false);
  const [search, setSearch] = useState('');
  const [tab, setTab] = useState('owed');

  const owed = useResource<FarmerOwed[]>(
    () => api.items<FarmerOwed>('/farmer-payments/owed'),
    [],
    [],
  );
  const runs = useResource<FarmerPaymentRun[]>(
    () => api.items<FarmerPaymentRun>('/farmer-payment-runs'),
    [],
    [],
  );
  const grades = useResource<Grade[]>(() => api.items<Grade>('/grades'), [], []);

  const me = {
    id: user.user?.id ?? null,
    canCreate: user.can('payment.create'),
    canApproveOwed: user.can('payment.approve'),
    canApproveSecond: user.can('second_payment.approve'),
    canPay: user.can('payment.execute'),
  };
  const currency = runs.value[0]?.currency ?? 'RWF';
  const money = (v: string | number) => `${formatPrice(String(v), currency)} ${currency}`;
  const totalOwed = owed.value.reduce((sum, o) => sum + Math.round(Number(o.owed) * 100), 0) / 100;
  const waiting = runs.value.filter((r) => r.status === 'pending_approval').length;
  const toPay = runs.value.filter((r) => r.status === 'approved').length;
  const shown = owed.value.filter(
    (o) =>
      !search.trim() ||
      `${o.full_name} ${o.farmer_number} ${o.phone ?? ''}`
        .toLowerCase()
        .includes(search.trim().toLowerCase()),
  );
  const reloadAll = () => {
    owed.reload();
    runs.reload();
  };

  const draftOwed = async () => {
    setBusy(true);
    setFailure('');
    setDone('');
    try {
      const r = await api.post<FarmerPaymentRun>('/farmer-payment-runs', {
        id: crypto.randomUUID(),
        kind: 'owed',
        note: 'What is owed to farmers',
      });
      setDone(
        `Run drawn up for ${r.farmers} farmers, ${money(r.total_amount)}. Somebody else has to approve it.`,
      );
      setOpen(r.id);
      setTab('runs');
      reloadAll();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const act = async (d: Deciding, reason: string, method: string, slip: File | null) => {
    setBusy(true);
    setFailure('');
    setDone('');
    try {
      const base = `/farmer-payment-runs/${d.id}`;
      if (d.what === 'pay')
        await api.post(`${base}/pay`, { method, ...(reason ? { reference: reason } : {}) });
      else if (d.what === 'approve') {
        const r = await api.post<FarmerPaymentRun>(`${base}/approve`, {});
        if (r.status === 'pending_approval') setDone(voteDone(r.approval));
      } else await api.post(`${base}/${d.what}`, { reason });
      setDeciding(null);
      // The run is paid whatever happens to the file, so a failed upload is told, not thrown.
      const why = d.what === 'pay' ? await sendSlip('farmer_run', d.id, slip) : null;
      if (why)
        setDone(
          `Marked as paid, but the slip was not attached (${why}). Open the run and attach it again.`,
        );
      reloadAll();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const ownedTab = (
    <div className="flex flex-col gap-4">
      {owed.error ? <Banner kind="danger">{errorMessage(owed.error)}</Banner> : null}
      {owed.isLoading ? (
        <Loading label="Adding up what is owed…" />
      ) : owed.value.length === 0 ? (
        <Empty
          title="Nobody is owed anything"
          hint="Every delivery bought so far has been paid for."
        />
      ) : (
        <>
          <Card>
            <div className="flex flex-wrap items-end gap-4">
              <div>
                <p className="text-sm font-semibold text-muted">Owed to farmers</p>
                <p className="text-2xl font-bold text-ink">{money(totalOwed)}</p>
                <p className="text-sm text-muted">{owed.value.length} farmers</p>
              </div>
              <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
                Search farmers
                <input
                  type="search"
                  value={search}
                  autoComplete="off"
                  placeholder="Name, number or phone"
                  className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
                  onChange={(e) => setSearch(e.target.value)}
                />
              </label>
              {me.canCreate ? (
                <Button busy={busy} onPress={draftOwed}>
                  Draw up a run for everyone owed
                </Button>
              ) : null}
            </div>
          </Card>
          <Card padded={false}>
            <Table caption="Farmers owed">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    Farmer
                  </th>
                  <th scope="col" className={TH}>
                    Phone
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Deliveries
                  </th>
                  <th scope="col" className={`${TH} text-right`}>
                    Owed
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((o) => (
                  <tr key={o.farmer_id}>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {o.full_name}
                      <span className="block font-mono text-xs font-normal text-muted">
                        {o.farmer_number}
                      </span>
                    </th>
                    <td className={TD}>{o.phone ?? '—'}</td>
                    <td className={`${TD} text-right`}>{o.deliveries}</td>
                    <td className={`${TD} text-right font-semibold text-ink`}>{money(o.owed)}</td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </Card>
        </>
      )}
    </div>
  );

  const secondTab = (
    <SecondPaymentForm
      seasons={seasons}
      grades={grades.value}
      onFailure={setFailure}
      onDrawn={(r) => {
        setFailure('');
        setDone(
          `Second payment drawn up for ${r.farmers} farmers, ${money(r.total_amount)}. Somebody else has to approve it.`,
        );
        setOpen(r.id);
        setTab('runs');
        reloadAll();
      }}
    />
  );

  const runsTab = (
    <div className="flex flex-col gap-4">
      {runs.error ? <Banner kind="danger">{errorMessage(runs.error)}</Banner> : null}
      {runs.isLoading ? (
        <Loading label="Loading runs…" />
      ) : runs.value.length === 0 ? (
        <Empty
          title="No runs yet"
          hint="Draw one up from What is owed, or start a second payment."
        />
      ) : (
        <Card padded={false}>
          <Table caption="Payment runs">
            <thead>
              <tr>
                <th scope="col" className={TH}>
                  Run
                </th>
                <th scope="col" className={`${TH} text-right`}>
                  Farmers
                </th>
                <th scope="col" className={`${TH} text-right`}>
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
              {runs.value.map((r) => {
                const a = runActions(r, me);
                return (
                  <tr key={r.id}>
                    <th scope="row" className={`${TD} font-semibold text-ink`}>
                      {labelFor(FARMER_RUN_KINDS, r.kind)}
                      <span className="block text-xs font-normal text-muted">
                        {new Date(r.created_at).toLocaleDateString()} · by {r.created_by ?? '—'}
                        {r.note ? ` · ${r.note}` : ''}
                      </span>
                    </th>
                    <td className={`${TD} text-right`}>{r.farmers}</td>
                    <td className={`${TD} text-right font-semibold text-ink`}>
                      {money(r.total_amount)}
                    </td>
                    <td className={TD}>
                      <Tag kind={runTone(r.status)}>{labelFor(FARMER_RUN_STATUSES, r.status)}</Tag>
                      {r.decision_reason &&
                      (r.status === 'rejected' || r.status === 'cancelled') ? (
                        <span className="block text-xs text-muted">{r.decision_reason}</span>
                      ) : null}
                      {r.status === 'paid' ? (
                        <span className="block text-xs text-muted">
                          {labelFor(FARMER_PAY_METHODS, r.pay_method ?? 'cash')}
                          {r.pay_reference ? ` · ${r.pay_reference}` : ''}
                        </span>
                      ) : null}
                      {progressText(r.approval) ? (
                        <span className="block text-xs text-muted">{progressText(r.approval)}</span>
                      ) : null}
                      {r.approval ? (
                        <CallApprovers
                          people={r.approval.approvers}
                          userId={user.user?.id ?? null}
                        />
                      ) : null}
                      {a.reason ? (
                        <span className="block text-xs text-muted">{a.reason}</span>
                      ) : null}
                    </td>
                    <td className={`${TD} whitespace-nowrap`}>
                      <Button variant="ghost" onPress={() => setOpen(open === r.id ? null : r.id)}>
                        {open === r.id ? 'Hide' : 'Open'}
                      </Button>
                      {a.approve ? (
                        <Button
                          variant="ghost"
                          onPress={() => setDeciding({ id: r.id, what: 'approve' })}
                        >
                          Approve
                        </Button>
                      ) : null}
                      {a.reject ? (
                        <Button
                          variant="ghost"
                          onPress={() => setDeciding({ id: r.id, what: 'reject' })}
                        >
                          Reject
                        </Button>
                      ) : null}
                      {a.pay ? (
                        <Button
                          variant="ghost"
                          onPress={() => setDeciding({ id: r.id, what: 'pay' })}
                        >
                          Pay out
                        </Button>
                      ) : null}
                      {a.cancel ? (
                        <Button
                          variant="ghost"
                          onPress={() => setDeciding({ id: r.id, what: 'cancel' })}
                        >
                          Cancel
                        </Button>
                      ) : null}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </Table>
        </Card>
      )}
      {open ? <RunDetail id={open} money={money} /> : null}
    </div>
  );

  return (
    <>
      <PageHeader
        title="Farmer payments"
        subtitle="Pay the farmers what is owed for the coffee bought, and top it up with a second payment. Somebody else approves every run."
      />
      {done ? <Banner kind="ok">{done}</Banner> : null}
      {failure ? <Banner kind="danger">{failure}</Banner> : null}
      {waiting > 0 ? (
        <Banner kind="warn">
          {waiting === 1
            ? 'One run is waiting for approval.'
            : `${waiting} runs are waiting for approval.`}
        </Banner>
      ) : null}
      {toPay > 0 && me.canPay ? (
        <Banner kind="info">
          {toPay === 1
            ? 'One approved run is ready to pay out.'
            : `${toPay} approved runs are ready to pay out.`}
        </Banner>
      ) : null}
      {deciding ? (
        <div className="my-4">
          <DecisionPrompt
            deciding={deciding}
            busy={busy}
            onCancel={() => setDeciding(null)}
            onConfirm={act}
          />
        </div>
      ) : null}
      <div className="mt-4">
        <Tabs
          label="Farmer payments"
          value={tab}
          onChange={setTab}
          items={[
            { id: 'owed', label: 'What is owed', count: owed.value.length, content: ownedTab },
            ...(me.canCreate
              ? [{ id: 'second', label: 'Second payment', content: secondTab }]
              : []),
            { id: 'runs', label: 'Runs', count: runs.value.length, content: runsTab },
          ]}
        />
      </div>
    </>
  );
}

function DecisionPrompt({
  deciding,
  busy,
  onCancel,
  onConfirm,
}: {
  deciding: Deciding;
  busy: boolean;
  onCancel: () => void;
  onConfirm: (d: Deciding, reason: string, method: string, slip: File | null) => void;
}) {
  const [method, setMethod] = useState('mobile_money');
  const [slip, setSlip] = useState<File | null>(null);
  const { what } = deciding;
  return (
    <div className="flex flex-col gap-3">
      {what === 'pay' ? (
        <label className="flex max-w-xs flex-col gap-1.5 text-sm font-semibold text-ink">
          Paid by
          <select
            value={method}
            className="rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
            onChange={(e) => setMethod(e.target.value)}
          >
            {FARMER_PAY_METHODS.map((m) => (
              <option key={m.value} value={m.value}>
                {m.label}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      {what === 'pay' ? (
        <SlipPicker
          file={slip}
          onChange={setSlip}
          label="Bank or mobile money confirmation"
          hint="The batch confirmation as a photo or a PDF, up to 5 MB. Optional."
        />
      ) : null}
      <Confirm
        title={
          what === 'approve'
            ? 'Approve this run?'
            : what === 'reject'
              ? 'Reject this run?'
              : what === 'cancel'
                ? 'Cancel this run?'
                : 'Mark this run as paid?'
        }
        detail={
          what === 'approve'
            ? 'Once as many people as the rule asks for have approved, it can be paid. A second payment is booked as a debt to the farmers then.'
            : what === 'reject'
              ? 'What it reserved is freed so it can be drawn up again.'
              : what === 'cancel'
                ? 'What it reserved is freed. A booked second payment is reversed, and the books show both.'
                : 'Do this once the money has left. It is recorded against each farmer’s deliveries and cannot be undone.'
        }
        confirmLabel={
          what === 'approve'
            ? 'Approve'
            : what === 'reject'
              ? 'Reject'
              : what === 'cancel'
                ? 'Cancel run'
                : 'Record as paid'
        }
        reasonLabel={
          what === 'approve'
            ? undefined
            : what === 'pay'
              ? 'Reference (mobile money batch, bank file or voucher)'
              : 'Why'
        }
        danger={what === 'reject' || what === 'cancel'}
        busy={busy}
        onConfirm={(reason) => onConfirm(deciding, reason, method, slip)}
        onCancel={onCancel}
      />
    </div>
  );
}

function RunDetail({ id, money }: { id: string; money: (v: string) => string }) {
  const user = useSession();
  const run = useResource<FarmerPaymentRun | null>(
    () => api.get<FarmerPaymentRun>(`/farmer-payment-runs/${id}`),
    null,
    [id],
  );
  const r = run.value;
  if (run.error) return <Banner kind="danger">{errorMessage(run.error)}</Banner>;
  if (!r) return <Loading label="Loading the run…" />;
  return (
    <Card
      heading={`${labelFor(FARMER_RUN_KINDS, r.kind)} · ${money(r.total_amount)} to ${r.farmers} farmers`}
    >
      <Table caption="Farmers in this run">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              Farmer
            </th>
            <th scope="col" className={TH}>
              Phone
            </th>
            {r.kind === 'second' ? (
              <th scope="col" className={`${TH} text-right`}>
                Kilos
              </th>
            ) : null}
            <th scope="col" className={`${TH} text-right`}>
              Amount
            </th>
          </tr>
        </thead>
        <tbody>
          {r.lines.map((l) => (
            <tr key={l.farmer_id}>
              <th scope="row" className={`${TD} font-semibold text-ink`}>
                {l.full_name}
                <span className="block font-mono text-xs font-normal text-muted">
                  {l.farmer_number}
                </span>
              </th>
              <td className={TD}>{l.phone ?? '—'}</td>
              {r.kind === 'second' ? (
                <td className={`${TD} text-right`}>
                  {l.kg ? Number(l.kg).toLocaleString('en-US') : '—'}
                </td>
              ) : null}
              <td className={`${TD} text-right font-semibold text-ink`}>{money(l.amount)}</td>
            </tr>
          ))}
        </tbody>
      </Table>
      <div className="mt-4">
        <Attachments
          ownerType="farmer_run"
          ownerId={r.id}
          canAttach={canAttachTo('farmer_run', user)}
        />
      </div>
    </Card>
  );
}

/**
 * A second payment: the season, optionally a range of delivery dates, and a rate per kg for each
 * grade. The system multiplies each farmer's kilos by the rates; how much to pay is the
 * cooperative's decision, so nothing is assumed.
 */
function SecondPaymentForm({
  seasons,
  grades,
  onDrawn,
  onFailure,
}: {
  seasons: ReturnType<typeof useSeasonChoice>;
  grades: Grade[];
  onDrawn: (r: FarmerPaymentRun) => void;
  onFailure: (message: string) => void;
}) {
  const [rates, setRates] = useState<Record<string, string>>({});
  const [problem, setProblem] = useState('');
  const form = useForm({
    initial: { from: '', to: '', note: 'Second payment' },
    rules: { note: [required('Say what the payment is for.')] },
    onSubmit: async (v) => {
      onFailure('');
      const bad = ratesProblem(rates);
      setProblem(bad ?? '');
      if (bad || !seasons.selected) return;
      try {
        const r = await api.post<FarmerPaymentRun>('/farmer-payment-runs', {
          id: crypto.randomUUID(),
          kind: 'second',
          session_id: seasons.selected.id,
          note: v.note.trim(),
          rates: ratesFrom(rates),
          ...(v.from ? { delivered_from: v.from } : {}),
          ...(v.to ? { delivered_to: v.to } : {}),
        });
        onDrawn(r);
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  if (seasons.isLoading) return <Loading label="Loading seasons…" />;
  if (!seasons.selected)
    return <Empty title="No season" hint="A second payment belongs to a buying season." />;
  return (
    <Card heading="Second payment">
      <form onSubmit={form.submit} className="flex max-w-3xl flex-col gap-4" noValidate>
        <p className="text-sm text-muted">
          Each farmer is paid their kilos times the rate for the grade. Coffee that already has a
          live second payment is left out, so nothing is topped up twice. Leave the dates empty for
          the whole season.
        </p>
        <SeasonPicker
          seasons={seasons.seasons}
          selectedId={seasons.selected.id}
          onSelect={seasons.select}
        />
        <div className="grid gap-4 sm:grid-cols-3">
          <TextField field={form.field('from')} label="Delivered from" type="date" />
          <TextField field={form.field('to')} label="Delivered up to" type="date" />
          <TextField field={form.field('note')} label="What it is for" />
        </div>
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 text-sm font-semibold text-ink">
            Rate per kg for each grade
          </legend>
          {grades.map((g) => (
            <label key={g.id} className="flex items-center gap-3 text-sm text-ink">
              <span className="w-56">{g.name}</span>
              <input
                inputMode="decimal"
                value={rates[g.id] ?? ''}
                placeholder="Not topped up"
                aria-label={`Rate per kg for ${g.name}`}
                className="w-40 rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink"
                onChange={(e) => setRates({ ...rates, [g.id]: e.target.value })}
              />
            </label>
          ))}
          {problem ? (
            <p role="alert" className="text-sm text-danger">
              {problem}
            </p>
          ) : null}
        </fieldset>
        <div>
          <Button type="submit" busy={form.submitting}>
            Draw up the second payment
          </Button>
        </div>
      </form>
    </Card>
  );
}
