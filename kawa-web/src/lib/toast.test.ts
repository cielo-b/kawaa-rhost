import { afterEach, describe, expect, it } from 'vitest';

import { toast } from './toast';

afterEach(() => toast.clear());

describe('toast', () => {
  it('adds and dismisses', () => {
    const id = toast.success('Saved');
    expect(toast.snapshot().map((t) => t.message)).toEqual(['Saved']);
    toast.dismiss(id);
    expect(toast.snapshot()).toEqual([]);
  });

  it('shows the same message twice in a row only once', () => {
    toast.error('No');
    toast.error('No');
    expect(toast.snapshot()).toHaveLength(1);
  });

  it('keeps only the newest few', () => {
    for (let i = 0; i < 8; i++) toast.success(`m${i}`);
    expect(toast.snapshot().map((t) => t.message)).toEqual(['m4', 'm5', 'm6', 'm7']);
  });

  it('ignores an empty message and keeps the list the same object until it changes', () => {
    const before = toast.snapshot();
    toast.success('  ');
    expect(toast.snapshot()).toBe(before);
  });
});

describe('snapshots', () => {
  it('returns the same object each time until something changes, on the server too', () => {
    expect(toast.serverSnapshot()).toBe(toast.serverSnapshot());
    expect(toast.snapshot()).toBe(toast.snapshot());
  });
});
