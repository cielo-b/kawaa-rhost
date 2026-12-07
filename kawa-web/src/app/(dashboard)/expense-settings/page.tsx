'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button, LinkButton } from '@/components/ui/button';
import { SelectField, TextField } from '@/components/ui/fields';
import { Banner, Card, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Modal } from '@/components/ui/modal';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import { filterCategories, starterMessage, type CategoryStatus } from '@/lib/expenses';
import { pattern, required, useForm } from '@/lib/form';
import {
  EXPENSE_TREATMENTS,
  labelFor,
  type ExpenseCategory,
  type ExpenseSettings,
} from '@/lib/models';
import { AMOUNT_PATTERN, editableAmount, formatPrice } from '@/lib/money';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

const FILTER_CLASS = 'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink';

export default function ExpenseSettingsPage() {
  return (
    <Guard orgWide permissions={['expense.manage']}>
      <ExpenseSettingsScreen />
    </Guard>
  );
}

/**
 * The two things a director decides about spending: the amount up to which an expense needs
 * no approval, and the kinds of expense people may choose from. Each kind has its own account in
 * the books, so what it cost can be read off them.
 */
function ExpenseSettingsScreen() {
  const settings = useResource<ExpenseSettings | null>(
    () => api.get<ExpenseSettings>('/expense-settings'),
    null,
    [],
  );
  const categories = useResource<ExpenseCategory[]>(
    () => api.items<ExpenseCategory>('/expense-categories'),
    [],
    [],
  );
  const [saved, setSaved] = useState('');
  const [failure, setFailure] = useState('');
  const [dialog, setDialog] = useState<'limit' | 'kind' | null>(null);
  const closeDialog = () => {
    setDialog(null);
    setFailure('');
  };

  const [adding, setAdding] = useState(false);
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<CategoryStatus>('all');
  const shown = filterCategories(categories.value, { search, status });

  /** Adds the usual kinds of expense that are missing; the API leaves any that are already there alone. */
  const addUsual = async () => {
    setAdding(true);
    setFailure('');
    setSaved('');
    try {
      const r = await api.post<{ items: ExpenseCategory[] }>('/expense-categories/starter', {});
      setSaved(starterMessage(r.items.length));
      categories.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setAdding(false);
    }
  };

  /** The kind being switched, so its button shows it is working and one change happens at a time. */
  const [toggling, setToggling] = useState<string | null>(null);
  const setActive = async (c: ExpenseCategory, active: boolean) => {
    setFailure('');
    setToggling(c.id);
    try {
      await api.patch(`/expense-categories/${c.id}`, { active });
      categories.reload();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setToggling(null);
    }
  };

  const inUse = categories.value.filter((c) => c.active).length;
  const limit = settings.value;
  const filtering = search.trim() !== '' || status !== 'all';

  return (
    <>
      <PageHeader
        title="Expense settings"
        subtitle="When an expense needs approval, and what kinds of expense there are."
      >
        <LinkButton href="/limits" variant="secondary">
          ← All limits
        </LinkButton>
      </PageHeader>

      {saved ? <Banner kind="ok">{saved}</Banner> : null}
      {failure && !dialog ? <Banner kind="danger">{failure}</Banner> : null}

      {dialog === 'limit' && limit ? (
        <Modal label="Change the approval limit" size="md" error={failure} onClose={closeDialog}>
          <LimitForm
            current={limit}
            onClose={closeDialog}
            onSaved={() => {
              setDialog(null);
              setSaved('Saved. It applies to expenses recorded from now on.');
              settings.reload();
            }}
            onFailure={setFailure}
          />
        </Modal>
      ) : null}
      {dialog === 'kind' ? (
        <Modal label="Add a kind of expense" size="md" error={failure} onClose={closeDialog}>
          <NewCategory
            onClose={closeDialog}
            onAdded={() => {
              setDialog(null);
              setSaved('Kind of expense added.');
              categories.reload();
            }}
            onFailure={setFailure}
          />
        </Modal>
      ) : null}

      <div className="flex max-w-5xl flex-col gap-5">
        {settings.error ? (
          <Banner kind="danger">{errorMessage(settings.error)}</Banner>
        ) : !limit ? (
          <Loading label="Loading the limit…" />
        ) : (
          <Card>
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="min-w-0">
                <p className="text-sm font-semibold text-muted">Approval limit</p>
                <p className="mt-1 text-3xl font-extrabold tracking-tight text-ink">
                  {limit.approval_limit === null
                    ? 'Every expense needs approval'
                    : `${formatPrice(limit.approval_limit, limit.currency)} ${limit.currency}`}
                </p>
                <p className="mt-2 max-w-2xl text-sm text-muted">
                  {limit.approval_limit === null
                    ? 'No amount is approved on its own. Anything recorded waits for somebody else.'
                    : 'An expense up to this amount is approved when it is recorded. Anything larger waits for somebody else who may approve expenses, never the person who recorded it.'}
                </p>
              </div>
              <Button
                variant="secondary"
                onPress={() => {
                  setSaved('');
                  setFailure('');
                  setDialog('limit');
                }}
              >
                Change limit
              </Button>
            </div>
          </Card>
        )}

        <Card padded={false}>
          <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
            <div>
              <h2 className="text-base font-bold text-ink">Kinds of expense</h2>
              {categories.value.length > 0 ? (
                <p className="mt-0.5 text-sm text-muted">
                  {inUse} in use
                  {categories.value.length > inUse
                    ? `, ${categories.value.length - inUse} not used`
                    : ''}
                </p>
              ) : null}
            </div>
            <div className="flex flex-wrap gap-2">
              {categories.value.length > 0 ? (
                <Button variant="ghost" busy={adding} onPress={addUsual}>
                  Add the usual ones
                </Button>
              ) : null}
              <Button
                onPress={() => {
                  setSaved('');
                  setFailure('');
                  setDialog('kind');
                }}
              >
                Add a kind
              </Button>
            </div>
          </div>

          {categories.isLoading ? (
            <div className="border-t border-line px-5 py-4">
              <Loading label="Loading categories…" />
            </div>
          ) : categories.value.length === 0 ? (
            <div className="flex flex-col items-start gap-3 border-t border-line px-5 py-6">
              <p className="max-w-2xl text-sm text-muted">
                There are none yet. Add the usual ones for a coffee cooperative, such as fuel for
                delivering coffee, electricity and water, repairs, sacks and bank charges, and
                change or retire any of them afterwards. Or add your own.
              </p>
              <Button variant="secondary" busy={adding} onPress={addUsual}>
                Add the usual kinds of expense
              </Button>
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-end gap-3 border-t border-line px-5 py-4">
                <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
                  Search
                  <input
                    type="search"
                    value={search}
                    placeholder="Name or account"
                    autoComplete="off"
                    className={FILTER_CLASS}
                    onChange={(e) => setSearch(e.target.value)}
                  />
                </label>
                <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
                  Show
                  <select
                    value={status}
                    className={FILTER_CLASS}
                    onChange={(e) => setStatus(e.target.value as CategoryStatus)}
                  >
                    <option value="all">All</option>
                    <option value="active">In use</option>
                    <option value="inactive">Not used</option>
                  </select>
                </label>
                {filtering ? (
                  <>
                    <p className="self-center text-sm text-muted" role="status">
                      Showing {shown.length} of {categories.value.length}
                    </p>
                    <Button
                      size="sm"
                      variant="ghost"
                      onPress={() => {
                        setSearch('');
                        setStatus('all');
                      }}
                    >
                      Clear filters
                    </Button>
                  </>
                ) : null}
              </div>
              <Table caption="Kinds of expense">
                <thead>
                  <tr>
                    <th scope="col" className={TH}>
                      Name
                    </th>
                    <th scope="col" className={TH}>
                      Counted as
                    </th>
                    <th scope="col" className={TH}>
                      Account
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
                  {shown.length === 0 ? (
                    <tr>
                      <td colSpan={5} className={`${TD} text-muted`}>
                        No kind of expense matches these filters.
                      </td>
                    </tr>
                  ) : (
                    shown.map((c) => (
                      <tr key={c.id} className={c.active ? '' : 'text-muted'}>
                        <th
                          scope="row"
                          className={`${TD} font-semibold ${c.active ? 'text-ink' : ''}`}
                        >
                          {c.name}
                        </th>
                        <td className={TD}>
                          {labelFor(EXPENSE_TREATMENTS, c.treatment).split(' (')[0]}
                        </td>
                        <td className={`${TD} font-mono text-sm`}>{c.account_code}</td>
                        <td className={TD}>
                          <Tag kind={c.active ? 'ok' : 'info'}>
                            {c.active ? 'In use' : 'Not used'}
                          </Tag>
                        </td>
                        <td className={`${TD} whitespace-nowrap text-right`}>
                          <Button
                            variant="ghost"
                            busy={toggling === c.id}
                            disabled={toggling !== null && toggling !== c.id}
                            onPress={() => void setActive(c, !c.active)}
                          >
                            {c.active ? 'Stop using' : 'Use again'}
                            <span className="sr-only"> {c.name}</span>
                          </Button>
                        </td>
                      </tr>
                    ))
                  )}
                </tbody>
              </Table>
            </>
          )}
        </Card>
      </div>
    </>
  );
}

function LimitForm({
  current,
  onClose,
  onSaved,
  onFailure,
}: {
  current: ExpenseSettings;
  onClose: () => void;
  onSaved: () => void;
  onFailure: (message: string) => void;
}) {
  const form = useForm({
    initial: {
      limit:
        current.approval_limit === null
          ? ''
          : editableAmount(current.approval_limit, current.currency),
      reason: '',
    },
    rules: {
      limit: [pattern(AMOUNT_PATTERN, 'Use digits, e.g. 50000, or leave it empty.')],
      reason: [required('Say why you are changing it.')],
    },
    onSubmit: async (v) => {
      onFailure('');
      try {
        await api.put('/expense-settings', {
          approval_limit: v.limit.trim() === '' ? null : v.limit.trim(),
          reason: v.reason.trim(),
        });
        onSaved();
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });

  return (
    <Card heading="Approval limit">
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <p className="text-sm text-muted">
          An expense up to this amount is approved when it is recorded. Anything larger waits for
          somebody else who may approve expenses, never the person who recorded it. Leave it empty
          and every expense needs approval.
        </p>
        <div className="grid gap-4">
          <TextField
            field={form.field('limit')}
            label={`Limit (${current.currency})`}
            inputMode="decimal"
            hint={
              current.approval_limit === null ? 'Now: every expense needs approval.' : undefined
            }
          />
          <TextField
            field={form.field('reason')}
            label="Why"
            hint="Kept in the audit log with the old limit."
          />
        </div>
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Save limit
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}

function NewCategory({
  onClose,
  onAdded,
  onFailure,
}: {
  onClose: () => void;
  onAdded: () => void;
  onFailure: (message: string) => void;
}) {
  const form = useForm({
    initial: { name: '', treatment: 'overhead' },
    rules: {
      name: [required('Name the kind of expense.')],
      treatment: [required('Choose how it is counted.')],
    },
    onSubmit: async (v) => {
      onFailure('');
      try {
        await api.post('/expense-categories', { name: v.name.trim(), treatment: v.treatment });
        onAdded();
        return;
      } catch (e) {
        onFailure(errorMessage(e));
        return;
      }
    },
  });
  return (
    <Card heading="Add a kind of expense">
      <form onSubmit={form.submit} className="flex flex-col gap-4" noValidate>
        <div className="grid gap-4">
          <TextField
            field={form.field('name')}
            label="New kind of expense"
            hint="For example Electricity, Fuel, Sacks."
          />
          <SelectField
            field={form.field('treatment')}
            label="Counted as"
            options={EXPENSE_TREATMENTS}
          />
        </div>
        <div className="flex gap-2">
          <Button type="submit" busy={form.submitting}>
            Add kind of expense
          </Button>
          <Button variant="ghost" onPress={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Card>
  );
}
