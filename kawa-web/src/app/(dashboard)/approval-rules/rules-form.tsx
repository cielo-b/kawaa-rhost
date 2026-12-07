'use client';

import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { Banner, Loading } from '@/components/ui/layout';
import { api } from '@/lib/api';
import {
  blankRow,
  payloadFrom,
  rowsFromBands,
  rowsProblem,
  type RuleRow,
} from '@/lib/approval-form';
import type { ApprovalBand, ApprovalKind, ApprovalVoter } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

const FIELD =
  'w-full rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink disabled:bg-brand-soft/40';

/**
 * Setting how many people must approve one kind of payment, and who, by amount. Each rule starts at an
 * amount and holds until the next one starts; the first starts at 0.
 *
 * The rows are plain state rather than a form hook: they repeat, and each has a list of people to tick.
 * Render it inside a `Modal`.
 */
export function RulesForm({
  kind,
  currency,
  bands,
  onClose,
  onSaved,
  onFailure,
}: {
  kind: ApprovalKind;
  currency: string;
  bands: ApprovalBand[];
  onClose: () => void;
  onSaved: () => void;
  onFailure: (message: string) => void;
}) {
  const [rows, setRows] = useState<RuleRow[]>(() => rowsFromBands(bands));
  const [reason, setReason] = useState('');
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);

  const candidates = useResource<ApprovalVoter[]>(
    () => api.items<ApprovalVoter>('/approval-rules/candidates', { kind }),
    [],
    [kind],
  );

  const change = (i: number, patch: Partial<RuleRow>) =>
    setRows((all) => all.map((r, n) => (n === i ? { ...r, ...patch } : r)));

  async function save() {
    const why =
      rowsProblem(rows) ?? (reason.trim() === '' ? 'Say why the rule is changing.' : null);
    setProblem(why ?? '');
    if (why) return;
    setBusy(true);
    onFailure('');
    try {
      await api.put(`/approval-rules/${kind}`, { bands: payloadFrom(rows), reason: reason.trim() });
      onSaved();
    } catch (e) {
      onFailure(errorMessage(e));
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-5">
      <p className="text-sm text-muted">
        Each rule applies from the amount it starts at until the next rule starts. Nobody approves
        what they recorded themselves, and one person rejecting is enough to stop it.
      </p>

      {candidates.isLoading && candidates.value.length === 0 ? (
        <Loading label="Loading who can approve…" />
      ) : null}

      {rows.map((r, i) => {
        const id = `rule-${i}`;
        return (
          <fieldset key={i} className="flex flex-col gap-3 rounded-card border border-line p-4">
            <legend className="px-1 text-sm font-bold text-ink">Rule {i + 1}</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              <label
                className="flex flex-col gap-1.5 text-sm font-semibold text-ink"
                htmlFor={`${id}-min`}
              >
                Applies from ({currency})
                <input
                  id={`${id}-min`}
                  value={i === 0 ? '0' : r.min}
                  readOnly={i === 0}
                  inputMode="decimal"
                  className={FIELD}
                  onChange={(e) => change(i, { min: e.target.value })}
                />
              </label>
              <label
                className="flex flex-col gap-1.5 text-sm font-semibold text-ink"
                htmlFor={`${id}-who`}
              >
                Who may approve
                <select
                  id={`${id}-who`}
                  value={r.who}
                  className={FIELD}
                  onChange={(e) => change(i, { who: e.target.value as RuleRow['who'] })}
                >
                  <option value="anyone">Anyone who is allowed to approve</option>
                  <option value="chosen">Only the people I choose</option>
                </select>
              </label>
            </div>

            {r.who === 'chosen' ? (
              <fieldset className="flex flex-col gap-1.5">
                <legend className="text-sm font-semibold text-ink">People</legend>
                {candidates.value.length === 0 && !candidates.isLoading ? (
                  <p className="text-sm text-muted">
                    Nobody holds this approval across the whole cooperative yet.
                  </p>
                ) : null}
                <div className="grid gap-1 sm:grid-cols-2">
                  {candidates.value.map((p) => (
                    <label key={p.id} className="flex items-center gap-2 text-sm text-ink">
                      <input
                        type="checkbox"
                        checked={r.people.includes(p.id)}
                        onChange={(e) =>
                          change(i, {
                            people: e.target.checked
                              ? [...r.people, p.id]
                              : r.people.filter((x) => x !== p.id),
                          })
                        }
                      />
                      {p.name}
                    </label>
                  ))}
                </div>
              </fieldset>
            ) : null}

            <label
              className="flex max-w-sm flex-col gap-1.5 text-sm font-semibold text-ink"
              htmlFor={`${id}-count`}
            >
              How many must approve
              <select
                id={`${id}-count`}
                value={r.who === 'chosen' && r.all ? 'all' : String(r.count)}
                className={FIELD}
                onChange={(e) =>
                  e.target.value === 'all'
                    ? change(i, { all: true })
                    : change(i, { all: false, count: Number(e.target.value) })
                }
              >
                {Array.from(
                  { length: r.who === 'chosen' ? Math.max(r.people.length, 1) : 5 },
                  (_, n) => n + 1,
                ).map((n) => (
                  <option key={n} value={n}>
                    {n === 1 ? 'One person' : `${n} different people`}
                  </option>
                ))}
                {r.who === 'chosen' ? <option value="all">All of the people chosen</option> : null}
              </select>
            </label>

            {i > 0 ? (
              <div>
                <Button
                  variant="ghost"
                  size="sm"
                  onPress={() => setRows((all) => all.filter((_, n) => n !== i))}
                >
                  Remove rule {i + 1}
                </Button>
              </div>
            ) : null}
          </fieldset>
        );
      })}

      {rows.length < 6 ? (
        <div>
          <Button variant="secondary" onPress={() => setRows((all) => [...all, blankRow()])}>
            Add a rule for larger amounts
          </Button>
        </div>
      ) : null}

      <label
        className="flex flex-col gap-1.5 text-sm font-semibold text-ink"
        htmlFor="rules-reason"
      >
        Why is this changing?
        <input
          id="rules-reason"
          value={reason}
          maxLength={300}
          className={FIELD}
          onChange={(e) => setReason(e.target.value)}
        />
      </label>

      {problem ? <Banner kind="danger">{problem}</Banner> : null}
      <div className="flex gap-2">
        <Button busy={busy} onPress={() => void save()}>
          Save the rules
        </Button>
        <Button variant="ghost" onPress={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
