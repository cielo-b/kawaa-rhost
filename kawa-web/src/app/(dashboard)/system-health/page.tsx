'use client';

import { useEffect, useState } from 'react';

import { Guard } from '@/components/guards';
import { Button } from '@/components/ui/button';
import { Banner, Card, Loading, PageHeader, Tag } from '@/components/ui/layout';
import { Select } from '@/components/ui/select';
import { TD, TH, Table } from '@/components/ui/table';
import { api } from '@/lib/api';
import {
  OVERALL,
  QUERY_SORTS,
  SERVICES,
  SERVICE_STATUS,
  diskUse,
  errorRate,
  formatBytes,
  formatDuration,
  formatUptime,
} from '@/lib/health';
import type { PlatformHealth } from '@/lib/models';
import { errorMessage } from '@/lib/problem';
import { useResource } from '@/lib/resource';
import { useDebounced } from '@/lib/server-pages';

const REFRESH_MS = 30_000;

const FIELD_CLASS =
  'rounded-field border border-line bg-white px-3 py-2 text-[15px] text-ink placeholder:text-muted/60';

interface QueryFilter {
  sort: string;
  search: string;
}

export default function SystemHealthPage() {
  return (
    <Guard systemAdmin>
      <SystemHealth />
    </Guard>
  );
}

/** Whether the platform is working, for whoever runs it. Checked again every half minute. */
function SystemHealth() {
  const [filter, setFilter] = useState<QueryFilter>({ sort: 'average', search: '' });
  const search = useDebounced(filter.search.trim());
  const health = useResource<PlatformHealth | null>(
    () =>
      api.get<PlatformHealth>('/platform/health', {
        query_sort: filter.sort,
        query_search: search,
      }),
    null,
    [filter.sort, search],
  );
  const { isLoading, reload } = health;

  // Counted from when the last check finished, so a slow one is never overtaken by the next.
  useEffect(() => {
    if (isLoading) return;
    const timer = setTimeout(reload, REFRESH_MS);
    return () => clearTimeout(timer);
  }, [isLoading, reload]);

  const report = health.value;

  return (
    <>
      <PageHeader
        title="System health"
        subtitle="Whether the platform and the services it depends on are working. Checked again every 30 seconds."
      >
        <Button onPress={reload} busy={isLoading}>
          Check now
        </Button>
      </PageHeader>

      <div className="flex flex-col gap-5">
        {health.error ? (
          <Banner kind="danger">
            {errorMessage(health.error)}
            {report ? ` What is shown below was checked at ${time(report.checked_at)}.` : ''}
          </Banner>
        ) : null}
        {report ? (
          <Report
            report={report}
            stale={Boolean(health.error)}
            filter={filter}
            onFilter={setFilter}
          />
        ) : isLoading ? (
          <Loading label="Checking…" />
        ) : null}
      </div>
    </>
  );
}

function time(iso: string): string {
  return new Date(iso).toLocaleTimeString();
}

function Report({
  report,
  stale,
  filter,
  onFilter,
}: {
  report: PlatformHealth;
  stale: boolean;
  filter: QueryFilter;
  onFilter: (filter: QueryFilter) => void;
}) {
  const { database, traffic, runtime } = report;
  const overall = OVERALL[report.status];

  return (
    <>
      {/* An old "all is well" would mislead beside a failed check. */}
      {stale ? null : (
        <Banner kind={overall.tone}>
          {overall.text} Checked at {time(report.checked_at)}.
        </Banner>
      )}

      <ul className="grid gap-4 md:grid-cols-3">
        {report.services.map((s) => (
          <li key={s.key}>
            <Card>
              <div className="flex items-start justify-between gap-2">
                <h2 className="text-base font-bold text-ink">{SERVICES[s.key].name}</h2>
                <Tag kind={SERVICE_STATUS[s.status].tone}>{SERVICE_STATUS[s.status].label}</Tag>
              </div>
              <p className="mt-1 text-sm text-muted">{SERVICES[s.key].purpose}</p>
              <p className="mt-2 text-sm font-semibold text-ink">
                {s.status === 'off' ? '—' : `Answered in ${s.latency_ms} ms`}
              </p>
            </Card>
          </li>
        ))}
      </ul>

      <div className="grid gap-4 lg:grid-cols-3">
        <Card heading="API">
          <Facts
            rows={[
              ['Running for', formatUptime(report.uptime_seconds)],
              ['Started', new Date(report.started_at).toLocaleString()],
              ['Environment', report.environment],
              ['Version', runtime.revision ? runtime.revision.slice(0, 8) : 'Not recorded'],
              ['Go', runtime.go_version.replace(/^go/, '')],
              ['Memory', formatBytes(runtime.memory_bytes)],
              ['Goroutines', runtime.goroutines.toLocaleString('en-US')],
              ['Phones listening', runtime.live_connections.toLocaleString('en-US')],
            ]}
          />
        </Card>
        <Card heading="Database">
          <Facts
            rows={[
              ['PostgreSQL', database.version || 'Unknown'],
              [
                'Connections in use',
                `${database.connections_in_use} of ${database.connections_max}`,
              ],
              ['Connections idle', String(database.connections_idle)],
              ['Waits for a connection', database.connection_waits.toLocaleString('en-US')],
            ]}
          />
        </Card>
        <Card heading="Requests since start">
          <Facts
            rows={[
              ['Served', traffic.requests.toLocaleString('en-US')],
              ['Server errors', traffic.server_errors.toLocaleString('en-US')],
              ['Error rate', errorRate(traffic.requests, traffic.server_errors)],
              ['Average time', `${Math.round(traffic.average_ms)} ms`],
            ]}
          />
        </Card>
      </div>

      <Storage report={report} />

      <SlowQueries queries={report.slow_queries ?? []} filter={filter} onFilter={onFilter} />

      <section className="flex flex-col gap-2">
        <h2 className="text-base font-bold text-ink">Latest server errors</h2>
        {traffic.recent_errors.length === 0 ? (
          <p className="text-sm text-muted">None since the API started.</p>
        ) : (
          <>
            <p className="text-sm text-muted">
              Search the server log for the request ID to find the cause.
            </p>
            <Table caption="Latest server errors, newest first">
              <thead>
                <tr>
                  <th scope="col" className={TH}>
                    When
                  </th>
                  <th scope="col" className={TH}>
                    Request
                  </th>
                  <th scope="col" className={TH}>
                    Status
                  </th>
                  <th scope="col" className={TH}>
                    Request ID
                  </th>
                </tr>
              </thead>
              <tbody>
                {traffic.recent_errors.map((e, i) => (
                  <tr key={`${e.request_id}-${i}`}>
                    <th scope="row" className={`${TD} font-medium whitespace-nowrap`}>
                      {new Date(e.at).toLocaleString()}
                    </th>
                    <td className={`${TD} font-mono text-xs`}>
                      {e.method} {e.route}
                    </td>
                    <td className={TD}>{e.status}</td>
                    <td className={`${TD} font-mono text-xs`}>{e.request_id}</td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </>
        )}
      </section>
    </>
  );
}

const BAR = { ok: 'bg-ok', warn: 'bg-warn', danger: 'bg-danger', info: 'bg-info' } as const;

/** How much room is left, and what is taking it. */
function Storage({ report }: { report: PlatformHealth }) {
  const { database, storage } = report;
  const disk = diskUse(storage);
  // Nothing about what is stored can be read from a database that does not answer.
  const known = Boolean(database.version);

  return (
    <div className="grid gap-4 lg:grid-cols-3">
      <Card heading="Server disk">
        {disk ? (
          <>
            <div className="mb-2 flex items-center justify-between gap-2">
              <p className="text-sm font-semibold text-ink">{disk.percent}% used</p>
              <Tag kind={disk.tone}>{disk.label}</Tag>
            </div>
            {/* The figures beside it say the same, so the bar is for the eye only. */}
            <div className="mb-3 h-2 overflow-hidden rounded-full bg-line" aria-hidden="true">
              <div className={`h-full ${BAR[disk.tone]}`} style={{ width: `${disk.percent}%` }} />
            </div>
            <Facts
              rows={[
                ['Free', formatBytes(storage.disk_free_bytes)],
                ['Total', formatBytes(storage.disk_total_bytes)],
              ]}
            />
          </>
        ) : (
          <p className="text-sm text-muted">The server could not read its disk.</p>
        )}
        <p className="mt-3 text-xs text-muted">
          The disk the API runs on. The database and file store may be on others.
        </p>
      </Card>
      <Card heading="Data stored">
        <Facts
          rows={[
            ['Database', known ? formatBytes(database.size_bytes) : 'Unknown'],
            ['Attached files', known ? storage.attached_files.toLocaleString('en-US') : 'Unknown'],
            ['Their size', known ? formatBytes(storage.attached_bytes) : 'Unknown'],
          ]}
        />
      </Card>
      <Card heading="Largest tables">
        {storage.largest_tables.length ? (
          <Facts rows={storage.largest_tables.map((t) => [t.name, formatBytes(t.size_bytes)])} />
        ) : (
          <p className="text-sm text-muted">Unknown</p>
        )}
      </Card>
    </div>
  );
}

const QUERY_COLUMNS = ['Query', 'Times run', 'Average', 'Slowest', 'Total'];

/** Where the database time goes, one statement at a time. */
function SlowQueries({
  queries,
  filter,
  onFilter,
}: {
  queries: PlatformHealth['slow_queries'];
  filter: QueryFilter;
  onFilter: (filter: QueryFilter) => void;
}) {
  const sortedBy = QUERY_SORTS.find((s) => s.value === filter.sort)?.label.toLowerCase();

  return (
    <Card heading="Top 10 slowest queries">
      <fieldset className="mb-3 flex flex-wrap items-end gap-3 border-0 p-0">
        <legend className="sr-only">Filter the queries</legend>
        <div className="flex flex-col gap-1.5 text-sm font-semibold text-ink">
          <label htmlFor="query-sort">Rank by</label>
          <Select
            id="query-sort"
            value={filter.sort}
            options={QUERY_SORTS}
            className={FIELD_CLASS}
            onChange={(sort) => onFilter({ ...filter, sort })}
          />
        </div>
        <label className="flex min-w-56 flex-1 flex-col gap-1.5 text-sm font-semibold text-ink">
          Search the query text
          <input
            type="search"
            value={filter.search}
            placeholder="A table or a word, such as farmers or UPDATE"
            className={FIELD_CLASS}
            onChange={(e) => onFilter({ ...filter, search: e.target.value })}
          />
        </label>
      </fieldset>
      {queries.length === 0 ? (
        <p className="text-sm text-muted" role="status">
          {filter.search.trim() ? 'No query contains that text.' : 'No queries timed yet.'}
        </p>
      ) : (
        <>
          <p className="mb-3 text-sm text-muted">
            Highest {sortedBy} first, since the API started. Open a query to read all of it; the
            values sent with it are not recorded.
          </p>
          <Table caption={`Database queries, highest ${sortedBy} first`}>
            <thead>
              <tr>
                {QUERY_COLUMNS.map((c) => (
                  <th key={c} scope="col" className={TH}>
                    {c}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {queries.map((q, i) => (
                <tr key={`${i}-${q.sql}`}>
                  <th scope="row" className={`${TD} w-full max-w-0 min-w-64 text-left font-normal`}>
                    <details className="group">
                      <summary className="cursor-pointer truncate font-mono text-xs group-open:whitespace-normal">
                        {q.sql.slice(0, 120)}
                      </summary>
                      <p className="mt-2 font-mono text-xs break-words">{q.sql}</p>
                    </details>
                  </th>
                  <td className={TD}>{q.calls.toLocaleString('en-US')}</td>
                  <td className={`${TD} font-semibold whitespace-nowrap`}>
                    {formatDuration(q.average_ms)}
                  </td>
                  <td className={`${TD} whitespace-nowrap`}>{formatDuration(q.max_ms)}</td>
                  <td className={`${TD} whitespace-nowrap`}>{formatDuration(q.total_ms)}</td>
                </tr>
              ))}
            </tbody>
          </Table>
        </>
      )}
    </Card>
  );
}

function Facts({ rows }: { rows: [string, string][] }) {
  return (
    <dl className="flex flex-col gap-2 text-sm">
      {rows.map(([label, value]) => (
        <div key={label} className="flex justify-between gap-3">
          <dt className="text-muted">{label}</dt>
          <dd className="text-right font-semibold text-ink">{value}</dd>
        </div>
      ))}
    </dl>
  );
}
