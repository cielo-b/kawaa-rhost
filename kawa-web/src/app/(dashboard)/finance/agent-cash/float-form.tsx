'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { pattern, required, useForm } from '@/lib/form';
import {
  FLOAT_KINDS,
  PAYOUT_METHODS,
  labelFor,
  type AgentMoney,
  type FloatKind,
} from '@/lib/models';
import { AMOUNT_PATTERN, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';

/**
 * Handing cash over, or taking it back. The site matters: the float belongs to
 * one site's buying, and the API refuses a site the agent does not work at. Used by the Agent money
 * page and by the cash book, so cash is handed over the same way from either.
 */
export function FloatForm({
  agent,
  kind,
  onClose,
  onSaved,
}: {
  agent: AgentMoney;
  kind: FloatKind;
  onClose: () => void;
  onSaved: (message: string) => void;
}) {
  const [failure, setFailure] = useState('');
  const giving = kind === 'issued';
  // The sites come with the agent's position: the accountant, who hands the cash over, is not
  // allowed to read the agent's profile, so the site list cannot be fetched from there.
  const sites = agent.sites.map((s) => ({ value: s.facility_id, label: s.facility_name }));

  const form = useForm({
    initial: {
      facility_id: sites[0]?.value ?? '',
      amount: '',
      method: 'cash',
      reference: '',
      note: '',
    },
    rules: {
      facility_id: [required('Choose the site this cash is for.')],
      amount: [
        required('How much?'),
        pattern(AMOUNT_PATTERN, 'An amount, like 500000 — digits, and at most two decimals.'),
      ],
    },
    onSubmit: async (v) => {
      setFailure('');
      try {
        await api.post(`/agents/${agent.agent_id}/cash-floats`, {
          session_id: agent.session_id,
          facility_id: v.facility_id,
          kind,
          amount: v.amount.trim(),
          method: v.method,
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
          ...(v.note.trim() ? { note: v.note.trim() } : {}),
        });
        onSaved(
          giving
            ? `${formatPrice(v.amount.trim(), agent.currency)} given to ${agent.full_name}.`
            : `${formatPrice(v.amount.trim(), agent.currency)} taken back from ${agent.full_name}.`,
        );
        return;
      } catch (e) {
        setFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card
      heading={giving ? `Give cash to ${agent.full_name}` : `Cash back from ${agent.full_name}`}
    >
      <p className="mb-4 text-sm text-muted">
        {giving
          ? 'The agent buys coffee with this. What they spend comes off their cash in hand as their deliveries reach the office.'
          : `They are holding ${formatPrice(agent.float_in_hand, agent.currency)}. More than that is refused.`}
      </p>
      <form onSubmit={form.submit} className="flex max-w-xl flex-col gap-4" noValidate>
        <div className="grid gap-4 sm:grid-cols-2">
          {sites.length > 1 ? (
            <SelectField field={form.field('facility_id')} label="Site" options={sites} />
          ) : null}
          <TextField
            field={form.field('amount')}
            label={`Amount (${agent.currency})`}
            placeholder="500000"
          />
          <SelectField field={form.field('method')} label="How" options={PAYOUT_METHODS} />
          <TextField
            field={form.field('reference')}
            label="Reference"
            hint="Voucher number, or the mobile money transaction."
          />
          <TextField field={form.field('note')} label="Note" />
        </div>
        {sites.length === 0 ? (
          <Banner kind="warn">
            This agent has no current site. Assign them to a site before handing over cash.
          </Banner>
        ) : null}
        {sites.length === 1 ? <p className="text-sm text-muted">For {sites[0]!.label}.</p> : null}
        {failure ? <Banner kind="danger">{failure}</Banner> : null}
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting} disabled={sites.length === 0}>
            {giving
              ? `Record ${labelFor(FLOAT_KINDS, 'issued').toLowerCase()}`
              : 'Record cash back'}
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
