import { describe, expect, it } from 'vitest';

import { actionLabel, changesOf, detailsOf, differenceOf } from './audit';

describe('audit changes', () => {
  it('compares a record field by field', () => {
    const changes = changesOf({
      data: {
        reason: 'typo',
        before: { received_kg: '50.000', fee_amount: '1000.00', sacks: 4 },
        after: { received_kg: '99.500', fee_amount: '1000.00', sacks: 4 },
      },
    })!;
    expect(changes.map((c) => [c.field, c.changed])).toEqual([
      ['received_kg', true],
      ['fee_amount', false],
      ['sacks', false],
    ]);
    expect(changes[0]!.difference).toBe('+49.500');
  });

  it('reads from/to and status pairs', () => {
    expect(changesOf({ data: { from: '1.00', to: '2.50', reason: 'x' } })![0]).toMatchObject({
      field: 'value',
      difference: '+1.50',
    });
    expect(changesOf({ data: { status_before: 'draft', status_after: 'open' } })![0]).toMatchObject(
      {
        field: 'status',
        changed: true,
        difference: null,
      },
    );
  });

  it('does not invent a comparison, and keeps the rest as details', () => {
    expect(changesOf({ data: { code: 'WS1', name: 'Station' } })).toBeNull();
    expect(detailsOf({ data: { reason: 'typo', before: { a: 1 }, after: { a: 2 } } })).toEqual([
      ['reason', 'typo'],
    ]);
  });

  it('shows a fall as a negative number', () => {
    expect(differenceOf('100', '60')).toBe('−40');
    expect(differenceOf('5', '5')).toBeNull();
    expect(differenceOf('a', '5')).toBeNull();
  });

  it('turns an action into words', () => {
    expect(actionLabel('dispatch.correct_receipt')).toBe('Dispatch · correct receipt');
  });
});
