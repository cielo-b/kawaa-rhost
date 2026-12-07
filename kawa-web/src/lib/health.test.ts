import { describe, expect, it } from 'vitest';

import { diskUse, errorRate, formatBytes, formatDuration, formatUptime } from './health';
import type { StorageHealth } from './models';

describe('formatUptime', () => {
  it('shows the two largest units', () => {
    expect(formatUptime(12)).toBe('Less than a minute');
    expect(formatUptime(5 * 60 + 30)).toBe('5 min');
    expect(formatUptime(2 * 3600 + 60)).toBe('2 h 1 min');
    expect(formatUptime(3 * 86_400 + 4 * 3600 + 59 * 60)).toBe('3 d 4 h');
  });
});

describe('formatBytes', () => {
  it('picks a unit that keeps the number short', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(2048)).toBe('2 KB');
    expect(formatBytes(14_145_215)).toBe('13.5 MB');
    expect(formatBytes(3 * 1024 ** 3)).toBe('3 GB');
  });
});

describe('errorRate', () => {
  it('never rounds a real failure down to none', () => {
    expect(errorRate(0, 0)).toBe('0%');
    expect(errorRate(100_000, 1)).toBe('under 0.1%');
    expect(errorRate(40, 1)).toBe('2.5%');
  });
});

describe('diskUse', () => {
  const disk = (free: number, total = 100) =>
    ({ disk_total_bytes: total, disk_free_bytes: free }) as StorageHealth;

  it('warns as the disk fills', () => {
    expect(diskUse(disk(60))).toEqual({ percent: 40, tone: 'ok', label: 'Enough room' });
    expect(diskUse(disk(10))?.label).toBe('Running low');
    expect(diskUse(disk(4))?.label).toBe('Almost full');
  });

  it('says nothing about a disk that could not be read', () => {
    expect(diskUse(disk(0, 0))).toBeNull();
  });
});

describe('formatDuration', () => {
  it('reads in milliseconds, then seconds', () => {
    expect([0.4, 42.4, 999.7, 1500].map(formatDuration)).toEqual([
      'under 1 ms',
      '42 ms',
      '1 s',
      '1.5 s',
    ]);
  });
});
