/** Narrowing the platform's list of organizations. The whole list is on the page, so it is filtered here. */
import type { Organization, OrganizationActivity } from './models';

export interface OrganizationFilter {
  /** Part of a name, code, place or contact. */
  search: string;
  /** A type, a status, or '' for any. */
  type: string;
  status: string;
  /** Cooperatives with a dry mill, those without, or '' for any organization. */
  dryMill: '' | 'yes' | 'no';
  /** How much it is used, or '' for any. */
  usage: '' | Usage;
}

export const NO_FILTER: OrganizationFilter = {
  search: '',
  type: '',
  status: '',
  dryMill: '',
  usage: '',
};

export type Usage = 'in_use' | 'quiet' | 'idle' | 'never';

export const USAGE: Record<Usage, { label: string; tone: 'ok' | 'warn' | 'danger' | 'info' }> = {
  in_use: { label: 'In use', tone: 'ok' },
  quiet: { label: 'Quiet', tone: 'warn' },
  idle: { label: 'Not used lately', tone: 'danger' },
  never: { label: 'Never signed in', tone: 'info' },
};

const DAY_MS = 86_400_000;

/** In use within the last week, quiet within the last 30 days, and otherwise not used lately. */
export function usageOf(activity: OrganizationActivity, now: Date = new Date()): Usage {
  if (!activity.last_active_at) return 'never';
  const days = (now.getTime() - new Date(activity.last_active_at).getTime()) / DAY_MS;
  if (days <= 7) return 'in_use';
  return days <= 30 ? 'quiet' : 'idle';
}

/** A moment as days gone by, counted by the calendar: "Today", "Yesterday", "12 days ago". */
export function daysAgo(iso: string, now: Date = new Date()): string {
  const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((midnight(now) - midnight(new Date(iso))) / DAY_MS);
  if (days <= 0) return 'Today';
  return days === 1 ? 'Yesterday' : `${days} days ago`;
}

export function filterOrganizations(
  list: Organization[],
  f: OrganizationFilter,
  activity: ReadonlyMap<string, OrganizationActivity> = new Map(),
): Organization[] {
  const q = f.search.trim().toLowerCase();
  return list.filter((o) => {
    if (f.type && o.type !== f.type) return false;
    if (f.status && o.status !== f.status) return false;
    if (f.usage) {
      const used = activity.get(o.id);
      if (!used || usageOf(used) !== f.usage) return false;
    }
    // Only a cooperative has or lacks a dry mill, so choosing either leaves out the rest.
    if (f.dryMill && (o.type !== 'cooperative' || o.has_dry_mill !== (f.dryMill === 'yes'))) {
      return false;
    }
    if (!q) return true;
    return [
      o.name,
      o.code,
      o.district,
      o.sector,
      o.cell,
      o.contact_name,
      o.contact_phone,
      o.contact_email,
    ].some((v) => v?.toLowerCase().includes(q));
  });
}
