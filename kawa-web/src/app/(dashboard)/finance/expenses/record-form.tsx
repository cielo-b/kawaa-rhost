'use client';

import { useState } from 'react';

import { SlipPicker } from '@/components/ui/slip-picker';
import { Button } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Loading } from '@/components/ui/layout';
import { api } from '@/lib/api';
import { pattern, required, useForm } from '@/lib/form';
import { EXPENSE_PAID_FROM, type Expense, type ExpenseCategory, type Facility } from '@/lib/models';
import { AMOUNT_PATTERN } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useSession } from '@/lib/session';
import { sendSlip } from '@/lib/slip-upload';

const WHOLE = 'whole';

/**
 * Recording an expense on its own: it reads the sites and categories itself, so any screen can
 * offer it (the Expenses page and the cash book do) and an expense is recorded the same way from
 * either. Render it inside a `Modal`.
 */
export function RecordExpense({
  onClose,
  onRecorded,
  onFailure,
}: {
  onClose: () => void;
  onRecorded: (x: Expense, slipWarning?: string) => void;
  onFailure: (message: string) => void;
}) {
  const user = useSession();
  const facilities = useResource<Facility[]>(() => api.all<Facility>('/facilities'), [], []);
  const categories = useResource<ExpenseCategory[]>(
    () => api.items<ExpenseCategory>('/expense-categories'),
    [],
    [],
  );
  const grant = user.me?.permissions.find((p) => p.code === 'expense.record');
  if (facilities.isLoading || categories.isLoading) {
    return (
      <section className="p-5">
        <Loading label="Loading…" />
      </section>
    );
  }
  const error = facilities.error ?? categories.error;
  if (error) {
    return (
      <section className="p-5">
        <Banner kind="danger">{errorMessage(error)}</Banner>
      </section>
    );
  }
  return (
    <RecordForm
      sites={facilities.value.filter((f) => user.can('expense.record', f.id))}
      wholeCooperative={grant?.all_facilities ?? false}
      categories={categories.value.filter((c) => c.active)}
      onClose={onClose}
      onRecorded={onRecorded}
      onFailure={onFailure}
    />
  );
}

/**
 * One expense. It holds a client id for as long as the form is open, so pressing the button twice,
 * or again after a dropped connection, records it once.
 */
export function RecordForm({
  sites,
  wholeCooperative,
  categories,
  onClose,
  onRecorded,
  onFailure,
}: {
  sites: Facility[];
  wholeCooperative: boolean;
  categories: ExpenseCategory[];
  onClose: () => void;
  onRecorded: (x: Expense, slipWarning?: string) => void;
  onFailure: (message: string) => void;
}) {
  const [expenseId] = useState(() => crypto.randomUUID());
  const [slip, setSlip] = useState<File | null>(null);
  const where = [
    ...(wholeCooperative ? [{ value: WHOLE, label: 'Whole cooperative' }] : []),
    ...sites.map((s) => ({ value: s.id, label: s.name })),
  ];
  const form = useForm({
    initial: {
      where: where[0]?.value ?? '',
      category: categories[0]?.id ?? '',
      amount: '',
      incurred_on: new Date().toISOString().slice(0, 10),
      paid_from: 'cash',
      supplier: '',
      receipt_no: '',
      note: '',
    },
    rules: {
      where: [required('Where was it spent?')],
      category: [required('Choose what it was for.')],
      amount: [required('How much?'), pattern(AMOUNT_PATTERN, 'Use digits, e.g. 15000.')],
      incurred_on: [required('When was it spent?')],
      paid_from: [required('How was it paid?')],
    },
    onSubmit: async (v) => {
      onFailure('');
      try {
        const x = await api.post<Expense>('/expenses', {
          id: expenseId,
          ...(v.where === WHOLE ? {} : { facility_id: v.where }),
          category_id: v.category,
          amount: v.amount.trim(),
          incurred_on: v.incurred_on,
          paid_from: v.paid_from,
          ...(v.supplier.trim() ? { supplier: v.supplier.trim() } : {}),
          ...(v.receipt_no.trim() ? { receipt_no: v.receipt_no.trim() } : {}),
          ...(v.note.trim() ? { note: v.note.trim() } : {}),
        });
        // The expense is saved whatever happens to the file, so a failed upload is told, not thrown.
        const why = await sendSlip('expense', expenseId, slip);
        onRecorded(x, why ?? undefined);
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card heading="Record an expense">
      {categories.length === 0 ? (
        <Banner kind="warn">
          There are no expense categories yet. A director adds them under Expense settings.
        </Banner>
      ) : (
        <form onSubmit={form.submit} className="flex max-w-3xl flex-col gap-4" noValidate>
          <div className="grid gap-4 sm:grid-cols-2">
            <SelectField field={form.field('where')} label="Where" options={where} />
            <SelectField
              field={form.field('category')}
              label="What for"
              options={categories.map((c) => ({ value: c.id, label: c.name }))}
            />
            <TextField field={form.field('amount')} label="Amount" inputMode="decimal" />
            <TextField field={form.field('incurred_on')} label="Date" type="date" />
            <SelectField
              field={form.field('paid_from')}
              label="Paid from"
              options={EXPENSE_PAID_FROM}
            />
            <TextField field={form.field('supplier')} label="Paid to (supplier)" />
            <TextField field={form.field('receipt_no')} label="Receipt or invoice number" />
            <TextField field={form.field('note')} label="Note" />
          </div>
          <SlipPicker
            file={slip}
            onChange={setSlip}
            label="Receipt or invoice"
            hint="A photo or a PDF, up to 5 MB. An approver can see it."
          />
          <div className="flex gap-2">
            <Button type="submit" busy={form.submitting}>
              Record expense
            </Button>
            <Button variant="ghost" onPress={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      )}
    </Card>
  );
}
