'use client';

import { useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { Banner, Card, Empty, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import { actionLabel, changesOf, detailsOf, showValue, type Change } from '@/lib/audit';
import { api } from '@/lib/api';
import { lastDays } from '@/lib/datetime';
import type { AuditEntry } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';

export default function AuditPage() {
  return (
    <Guard orgWide permissions={['audit.read']}>
      <Audit />
    </Guard>
  );
}

const FIELD_CLASS =
  'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink placeholder:text-muted/60';

const QUICK_RANGES = [
  { days: 1, label: 'Today' },
  { days: 7, label: '7 days' },
  { days: 15, label: '15 days' },
  { days: 30, label: '30 days' },
];

/** A date input's day as the start of that local day, as RFC 3339. */
const dayStart = (date: string, plusDays = 0): string | undefined => {
  if (!date) return undefined;
  const [y, m, d] = date.split('-').map(Number);
  return new Date(y!, m! - 1, d! + plusDays).toISOString();
};

/** Who did what, and where something changed, what it was and what it became. */
function Audit() {
  const [range, setRange] = useState(() => lastDays(1));
  const [search, setSearch] = useState('');

  const entries = useResource<AuditEntry[]>(
    () =>
      api.all<AuditEntry>('/audit-logs', {
        from: dayStart(range.from),
        to: dayStart(range.to, 1),
      }),
    [],
    [range.from, range.to],
  );

  const needle = search.trim().toLowerCase();
  const shown = entries.value.filter(
    (e) =>
      !needle ||
      `${e.action} ${e.entity_type} ${e.actor_name ?? ''} ${e.entity_id ?? ''}`
        .toLowerCase()
        .includes(needle),
  );

  return (
    <>
      <PageHeader
        title="Audit log"
        subtitle="Who did what, and when. Where something was changed, open the entry to see what it was before, what it is now, and the difference."
      />

      <div className="flex flex-col gap-5">
        <Card>
          <fieldset className="flex flex-wrap items-end gap-3 border-0 p-0">
            <legend className="sr-only">Filters</legend>
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              From
              <input
                type="date"
                value={range.from}
                max={range.to || undefined}
                className={FIELD_CLASS}
                onChange={(e) => setRange({ ...range, from: e.target.value })}
              />
            </label>
            <label className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
              To
              <input
                type="date"
                value={range.to}
                min={range.from || undefined}
                className={FIELD_CLASS}
                onChange={(e) => setRange({ ...range, to: e.target.value })}
              />
            </label>
            {QUICK_RANGES.map((q) => {
              const r = lastDays(q.days);
              const active = r.from === range.from && r.to === range.to;
              return (
                <Button
                  key={q.days}
                  size="sm"
                  variant={active ? 'primary' : 'ghost'}
                  onPress={() => setRange(r)}
                >
                  {q.label}
                  {active ? <span className="sr-only"> (selected)</span> : null}
                </Button>
              );
            })}
            <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
              Search
              <input
                type="search"
                value={search}
                placeholder="Person, action or record"
                className={FIELD_CLASS}
                onChange={(e) => setSearch(e.target.value)}
              />
            </label>
          </fieldset>
        </Card>

        {entries.isLoading ? (
          <Loading label="Loading the audit log…" />
        ) : entries.error ? (
          <Banner kind="danger">{errorMessage(entries.error)}</Banner>
        ) : shown.length === 0 ? (
          <Empty title="Nothing recorded" hint="No entries match these dates and search." />
        ) : (
          <Card padded={false}>
            <Table caption="Audit log">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    When
                  </th>
                  <th scope="col" className={TH}>
                    Who
                  </th>
                  <th scope="col" className={TH}>
                    What
                  </th>
                  <th scope="col" className={TH}>
                    Record
                  </th>
                  <th scope="col" className={TH}>
                    Detail
                  </th>
                </tr>
              </thead>
              <tbody>
                {shown.map((e) => (
                  <Row key={e.id} entry={e} />
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </div>
    </>
  );
}

function Row({ entry }: { entry: AuditEntry }) {
  const changes = changesOf(entry);
  const details = detailsOf(entry);
  const edited = changes?.filter((c) => c.changed).length ?? 0;
  return (
    <tr>
      <td className={`${TD} whitespace-nowrap`}>{new Date(entry.created_at).toLocaleString()}</td>
      <td className={TD}>{entry.actor_name ?? 'System'}</td>
      <td className={`${TD} font-semibold text-ink`}>{actionLabel(entry.action)}</td>
      <td className={TD}>
        {entry.entity_type.replace(/_/g, ' ')}
        {entry.entity_id ? (
          <span className="block font-mono text-xs text-muted">{entry.entity_id.slice(0, 8)}</span>
        ) : null}
      </td>
      <td className={TD}>
        {changes || details.length > 0 ? (
          <details>
            <summary className="cursor-pointer font-semibold text-brand-dark">
              {changes ? (
                <>
                  {edited} {edited === 1 ? 'change' : 'changes'}
                </>
              ) : (
                'Details'
              )}
            </summary>
            {changes ? <ChangeTable changes={changes} /> : null}
            {details.length > 0 ? (
              <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
                {details.map(([k, v]) => (
                  <div key={k} className="contents">
                    <dt className="font-semibold text-muted">{k.replace(/_/g, ' ')}</dt>
                    <dd className="break-all text-ink">{showValue(v)}</dd>
                  </div>
                ))}
              </dl>
            ) : null}
          </details>
        ) : (
          <span className="text-muted">—</span>
        )}
      </td>
    </tr>
  );
}

function ChangeTable({ changes }: { changes: Change[] }) {
  return (
    <table className="mt-2 w-full min-w-96 border-collapse text-xs">
      <caption className="sr-only">What changed</caption>
      <thead>
        <tr>
          <th scope="col" className="py-1 pr-3 text-left font-bold text-muted">
            Field
          </th>
          <th scope="col" className="py-1 pr-3 text-left font-bold text-muted">
            Before
          </th>
          <th scope="col" className="py-1 pr-3 text-left font-bold text-muted">
            After
          </th>
          <th scope="col" className="py-1 text-left font-bold text-muted">
            Difference
          </th>
        </tr>
      </thead>
      <tbody>
        {changes.map((c) => (
          <tr key={c.field} className={c.changed ? '' : 'text-muted'}>
            <th scope="row" className="py-1 pr-3 text-left font-semibold">
              {c.field.replace(/_/g, ' ')}
            </th>
            <td className="py-1 pr-3 break-all">{showValue(c.before)}</td>
            <td className={`py-1 pr-3 break-all ${c.changed ? 'font-semibold text-ink' : ''}`}>
              {showValue(c.after)}
            </td>
            <td className="py-1">
              {c.changed ? (
                (c.difference ?? <Tag kind="warn">Changed</Tag>)
              ) : (
                <span>no change</span>
              )}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
