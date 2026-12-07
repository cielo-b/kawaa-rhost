'use client';

import { Card } from '@/components/ui/layout';
import { TD, TH, Table } from '@/components/ui/table';
import type { SessionEvent, SessionSite } from '@/lib/models';

/**
 * How each transition reads. The codes come from the API
 * (`backend/internal/modules/sessions/sessions.go`); an unknown one is shown as
 * it arrived rather than hidden, because a season's history is an audit trail
 * and a row this dashboard cannot name is still a row that happened.
 */
const EVENTS: Record<string, string> = {
  created: 'Season created',
  opened: 'Season opened',
  closing_started: 'Started closing',
  closed: 'Season closed',
  reopened: 'Season reopened',
  site_opened: 'Site opened',
  site_closed: 'Site closed',
  site_reopened: 'Site reopened',
};

/**
 * Everything that has happened to this season, newest first.
 *
 * This is why reopening asks for a reason: an auditor reading this needs to see
 * not just that a closed season was reopened, but why and by whom. The API
 * sends it on the detail endpoint only.
 */
export function History({ events, sites }: { events: SessionEvent[]; sites: SessionSite[] }) {
  if (events.length === 0) return null;

  const siteNames = new Map(sites.map((s) => [s.facility_id, s.facility_name]));

  // Newest first, without mutating what the resource holds.
  const newestFirst = [...events].sort((a, b) => b.occurred_at.localeCompare(a.occurred_at));

  return (
    <Card heading="History">
      <Table caption="What has happened to this season">
        <thead>
          <tr>
            <th scope="col" className={TH}>
              When
            </th>
            <th scope="col" className={TH}>
              What
            </th>
            <th scope="col" className={TH}>
              Site
            </th>
            <th scope="col" className={TH}>
              Reason
            </th>
          </tr>
        </thead>
        <tbody>
          {newestFirst.map((e, i) => (
            <tr key={`${e.occurred_at}-${e.event}-${i}`}>
              <th scope="row" className={`${TD} text-xs font-normal whitespace-nowrap text-muted`}>
                {new Date(e.occurred_at).toLocaleString()}
              </th>
              <td className={`${TD} font-semibold text-ink`}>{EVENTS[e.event] ?? e.event}</td>
              <td className={TD}>
                {e.facility_id ? (siteNames.get(e.facility_id) ?? e.facility_id) : '—'}
              </td>
              <td className={TD}>{e.reason ?? '—'}</td>
            </tr>
          ))}
        </tbody>
      </Table>
    </Card>
  );
}
