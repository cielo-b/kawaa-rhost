import { describe, expect, it } from 'vitest';

import {
  MAX_FILE_BYTES,
  attachAfterSave,
  countRequests,
  fileProblem,
  ownerForSource,
  sizeText,
} from './attachments';

describe('fileProblem', () => {
  const file = (over: Partial<{ name: string; size: number; type: string }> = {}) => ({
    name: 'slip.png',
    size: 1000,
    type: 'image/png',
    ...over,
  });

  it('takes photos and PDFs', () => {
    for (const type of ['image/jpeg', 'image/png', 'image/webp', 'application/pdf']) {
      expect(fileProblem(file({ type }))).toBeNull();
    }
  });
  it('refuses an empty file, a large one and another kind', () => {
    expect(fileProblem(file({ size: 0 }))).toMatch(/empty/);
    expect(fileProblem(file({ size: MAX_FILE_BYTES + 1 }))).toMatch(/5 MB/);
    expect(fileProblem(file({ size: MAX_FILE_BYTES }))).toBeNull();
    expect(fileProblem(file({ type: 'text/html' }))).toMatch(/photo/);
  });
  it('leaves a file the browser could not type to the server', () => {
    expect(fileProblem(file({ type: '' }))).toBeNull();
  });
});

describe('sizeText', () => {
  it('reads in the unit that fits', () => {
    expect(sizeText(900)).toBe('900 B');
    expect(sizeText(230 * 1024)).toBe('230 KB');
    expect(sizeText(1.5 * 1024 * 1024)).toBe('1.5 MB');
  });
});

describe('attachAfterSave', () => {
  it('is quiet when the file went up', async () => {
    expect(
      await attachAfterSave(
        () => Promise.resolve(),
        () => 'x',
      ),
    ).toBeNull();
  });
  it('turns a failure into words rather than throwing', async () => {
    const said = await attachAfterSave(
      () => Promise.reject(new Error('boom')),
      (e) => (e as Error).message,
    );
    expect(said).toBe('boom');
  });
});

describe('ownerForSource', () => {
  it('maps the movements that have a record to attach to', () => {
    expect(ownerForSource('expense')).toBe('expense');
    expect(ownerForSource('cash_book')).toBe('cash_book_entry');
    expect(ownerForSource('stock_sale_payment')).toBe('sale_payment');
    expect(ownerForSource('buyer_advance')).toBe('buyer_advance');
    expect(ownerForSource('farmer_run')).toBe('farmer_run');
  });
  it('has nothing for the rest', () => {
    expect(ownerForSource('labour_payment')).toBeNull();
    expect(ownerForSource('agent_cash_float')).toBeNull();
  });
});

describe('countRequests', () => {
  it('groups by kind, drops repeats and cuts long lists into batches', () => {
    const records = [
      { type: 'expense' as const, id: 'a' },
      { type: 'expense' as const, id: 'a' },
      { type: 'expense' as const, id: 'b' },
      { type: 'cash_book_entry' as const, id: 'c' },
    ];
    expect(countRequests(records)).toEqual([
      { type: 'expense', ids: ['a', 'b'] },
      { type: 'cash_book_entry', ids: ['c'] },
    ]);
    const many = Array.from({ length: 5 }, (_, i) => ({ type: 'expense' as const, id: `x${i}` }));
    expect(countRequests(many, 2).map((r) => r.ids.length)).toEqual([2, 2, 1]);
  });
});
