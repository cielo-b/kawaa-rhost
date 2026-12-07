'use client';

import { useState, type ReactNode } from 'react';

import { Button } from '@/components/ui/button';
import { Modal, ModalBody } from '@/components/ui/modal';
import { Select } from '@/components/ui/select';
import { api } from '@/lib/api';
import { dateInput } from '@/lib/datetime';
import { repaymentProblem } from '@/lib/loans';
import type { Loan } from '@/lib/models';
import { money } from '@/lib/oversight';
import { errorMessage } from '@/lib/problem';

const INPUT = 'w-full rounded-field border border-line bg-white px-3 py-2 text-sm';
const ACCOUNTS = [
  { value: 'bank', label: 'Bank' },
  { value: 'cash', label: 'Cash box' },
  { value: 'mobile_money', label: 'Mobile money' },
];

function Action({
  title,
  check,
  send,
  onClose,
  onSaved,
  children,
}: {
  title: string;
  check: () => string;
  send: () => Promise<unknown>;
  onClose: () => void;
  onSaved: () => void;
  children: ReactNode;
}) {
  const [failure, setFailure] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    const problem = check();
    setFailure(problem);
    if (problem) return;
    setBusy(true);
    try {
      await send();
      onSaved();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal label={title} onClose={onClose} error={failure}>
      <ModalBody title={title}>
        <div className="flex flex-col gap-4">
          {children}
          <div className="flex gap-2">
            <Button busy={busy} onPress={() => void submit()}>
              Save
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </div>
      </ModalBody>
    </Modal>
  );
}

function Input({
  label,
  value,
  onChange,
  type = 'text',
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  type?: 'text' | 'date';
}) {
  return (
    <label className="text-sm text-ink">
      {label}
      <input
        type={type}
        className={INPUT}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  );
}

export function RecordLoan({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [id] = useState(() => crypto.randomUUID());
  const [v, setV] = useState(() => ({
    lender: '',
    principal: '',
    interest: '',
    received: dateInput(new Date()),
    due: '',
    account: 'bank',
    reference: '',
  }));
  const set = (patch: Partial<typeof v>) => setV((x) => ({ ...x, ...patch }));
  return (
    <Action
      title="Record a loan"
      onClose={onClose}
      onSaved={onSaved}
      check={() =>
        !v.lender.trim()
          ? 'Name who lent it.'
          : !/^\d+(\.\d{1,2})?$/.test(v.principal.trim()) || Number(v.principal) <= 0
            ? 'Give the amount borrowed.'
            : v.interest.trim() && !/^\d+(\.\d{1,2})?$/.test(v.interest.trim())
              ? 'Interest is a percentage, like 12.5.'
              : !v.received
                ? 'When was the money received?'
                : v.due && v.due < v.received
                  ? 'It cannot be due before it was received.'
                  : ''
      }
      send={() =>
        api.post('/loans', {
          id,
          lender: v.lender.trim(),
          principal: v.principal.trim(),
          ...(v.interest.trim() ? { interest_percent: v.interest.trim() } : {}),
          received_on: v.received,
          ...(v.due ? { due_on: v.due } : {}),
          ...(v.account === 'booked' ? {} : { money_account: v.account }),
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
        })
      }
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <Input label="Lender" value={v.lender} onChange={(lender) => set({ lender })} />
        <Input
          label="Amount borrowed"
          value={v.principal}
          onChange={(principal) => set({ principal })}
        />
        <Input
          label="Interest, % a year (optional)"
          value={v.interest}
          onChange={(interest) => set({ interest })}
        />
        <Input
          label="Reference (optional)"
          value={v.reference}
          onChange={(reference) => set({ reference })}
        />
        <Input
          label="Received on"
          type="date"
          value={v.received}
          onChange={(received) => set({ received })}
        />
        <Input
          label="Due back by (optional)"
          type="date"
          value={v.due}
          onChange={(due) => set({ due })}
        />
      </div>
      <label className="text-sm text-ink">
        Where the money came in
        <Select
          aria-label="Where the money came in"
          className={INPUT}
          value={v.account}
          onChange={(account) => set({ account })}
          options={[...ACCOUNTS, { value: 'booked', label: 'It is already in the books' }]}
        />
      </label>
      <p className="text-xs text-muted">
        Choose “already in the books” for a loan entered through the cash book before, so it is not
        counted twice.
      </p>
    </Action>
  );
}

export function RepayLoan({
  loan,
  onClose,
  onSaved,
}: {
  loan: Loan;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [id] = useState(() => crypto.randomUUID());
  const [v, setV] = useState(() => ({
    principal: '',
    interest: '',
    method: 'bank',
    paid: dateInput(new Date()),
    reference: '',
  }));
  const set = (patch: Partial<typeof v>) => setV((x) => ({ ...x, ...patch }));
  return (
    <Action
      title={`Repayment to ${loan.lender}`}
      onClose={onClose}
      onSaved={onSaved}
      check={() =>
        repaymentProblem(v.principal, v.interest, loan.outstanding) ||
        (v.paid ? '' : 'When was it paid?')
      }
      send={() =>
        api.post(`/loans/${loan.id}/repayments`, {
          id,
          ...(v.principal.trim() ? { principal: v.principal.trim() } : {}),
          ...(v.interest.trim() ? { interest: v.interest.trim() } : {}),
          method: v.method,
          paid_on: v.paid,
          ...(v.reference.trim() ? { reference: v.reference.trim() } : {}),
        })
      }
    >
      <p className="text-sm text-muted">Still owed: {money(loan.outstanding, loan.currency)}.</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <Input
          label="Paid off the loan"
          value={v.principal}
          onChange={(principal) => set({ principal })}
        />
        <Input
          label="Interest paid"
          value={v.interest}
          onChange={(interest) => set({ interest })}
        />
        <Input label="Paid on" type="date" value={v.paid} onChange={(paid) => set({ paid })} />
        <Input
          label="Reference (optional)"
          value={v.reference}
          onChange={(reference) => set({ reference })}
        />
      </div>
      <label className="text-sm text-ink">
        Paid from
        <Select
          aria-label="Paid from"
          className={INPUT}
          value={v.method}
          onChange={(method) => set({ method })}
          options={ACCOUNTS}
        />
      </label>
    </Action>
  );
}
