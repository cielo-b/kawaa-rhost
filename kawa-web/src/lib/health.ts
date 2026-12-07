import type { PlatformHealth, ServiceHealth, StorageHealth } from './models';

type Tone = 'ok' | 'warn' | 'danger' | 'info';

export const OVERALL: Record<PlatformHealth['status'], { tone: Tone; text: string }> = {
  ok: { tone: 'ok', text: 'Everything is working.' },
  degraded: { tone: 'warn', text: 'The platform is running, but part of it is not working.' },
  down: { tone: 'danger', text: 'The database cannot be reached, so the platform is not working.' },
};

export const SERVICE_STATUS: Record<ServiceHealth['status'], { tone: Tone; label: string }> = {
  ok: { tone: 'ok', label: 'Working' },
  down: { tone: 'danger', label: 'Not reachable' },
  off: { tone: 'info', label: 'Not set up' },
};

/** What each dependency is, and what stops without it. */
export const SERVICES: Record<ServiceHealth['key'], { name: string; purpose: string }> = {
  database: { name: 'Database', purpose: 'Holds every record. Nothing works without it.' },
  redis: { name: 'Redis', purpose: 'Needed for two-step sign-in.' },
  file_store: { name: 'File store', purpose: 'Keeps attached payment slips and receipts.' },
};

/** How long something has been running, in its two largest units: "3 d 4 h". */
export function formatUptime(seconds: number): string {
  if (seconds < 60) return 'Less than a minute';
  const days = Math.floor(seconds / 86_400);
  const hours = Math.floor((seconds % 86_400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days} d ${hours} h`;
  if (hours > 0) return `${hours} h ${minutes} min`;
  return `${minutes} min`;
}

export function formatBytes(bytes: number): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let n = bytes;
  let unit = 0;
  while (n >= 1024 && unit < units.length - 1) {
    n /= 1024;
    unit++;
  }
  return `${n.toLocaleString('en-US', { maximumFractionDigits: unit < 2 ? 0 : 1 })} ${units[unit]}`;
}

/** What the slowest queries can be ranked by, as the API names them. */
export const QUERY_SORTS = [
  { value: 'average', label: 'Average time' },
  { value: 'slowest', label: 'Slowest single run' },
  { value: 'total', label: 'Total time' },
  { value: 'calls', label: 'Times run' },
];

/** A query's time: "under 1 ms", "42 ms", "1.5 s". */
export function formatDuration(ms: number): string {
  if (ms < 1) return 'under 1 ms';
  if (ms < 999.5) return `${Math.round(ms)} ms`;
  return `${(ms / 1000).toLocaleString('en-US', { maximumFractionDigits: 1 })} s`;
}

/** The share of requests that failed on the server's side. A rare failure never reads as none. */
export function errorRate(requests: number, errors: number): string {
  if (requests === 0 || errors === 0) return '0%';
  const percent = (errors / requests) * 100;
  return percent < 0.1
    ? 'under 0.1%'
    : `${percent.toLocaleString('en-US', { maximumFractionDigits: 1 })}%`;
}

export interface DiskUse {
  /** Share of the disk that is taken, 0 to 100. */
  percent: number;
  tone: Tone;
  label: string;
}

/** How full the disk is, or null when the server could not read it. Low is under 15% free. */
export function diskUse(s: StorageHealth): DiskUse | null {
  if (s.disk_total_bytes <= 0) return null;
  const free = s.disk_free_bytes / s.disk_total_bytes;
  const percent = Math.round((1 - free) * 100);
  if (free < 0.05) return { percent, tone: 'danger', label: 'Almost full' };
  if (free < 0.15) return { percent, tone: 'warn', label: 'Running low' };
  return { percent, tone: 'ok', label: 'Enough room' };
}
